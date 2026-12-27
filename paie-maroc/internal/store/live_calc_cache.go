package store

import (
	"context"
	"strings"
	"sync"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Live calculation memo of draft entries.
//
// Entries without a frozen snapshot (draft months) are read from the live
// master record, so the calc_* columns never cache them (period_calc_cache.go)
// and every ListPeriods / GetPeriod / dashboard used to transfer, decode and
// recalculate the whole draft month. This memo keeps, in this process only,
// the engine results of such entries keyed by a digest PostgreSQL computes
// over every input decodePeriodEmployee reads (the employee columns, profile,
// the month's columns and variables, snapshot) for that period and employee. A result is reused
// only when that digest is unchanged, so any write — by any path: save,
// navette, relay, import, restore, SQL console — simply misses and is
// recalculated as before. The engine is pure (no settings or clock once the
// period is set), and the memo lives and dies with the running binary.

// liveDigestSQL is the digest of every input of one entry (alias pe / e),
// keyed by (period, employee id): the month's numbers as they are, and a 64-bit
// hash of each text column taken separately (so no two different column sets
// can concatenate alike). A changed input that kept its digest would need a
// 64-bit hash collision on that very column. hashtextextended is several
// times cheaper than md5 here, and only ever compared within this process.
const liveDigestSQL = `concat_ws(',',
	hashtextextended(e.first_name, 0), hashtextextended(e.last_name, 0), hashtextextended(e.cin, 0),
	hashtextextended(e.cnss, 0), hashtextextended(e.rib, 0), hashtextextended(e.hire_date, 0),
	hashtextextended(e.job_title, 0), hashtextextended(e.site_id, 0), hashtextextended(e.profile_json, 0),
	hashtextextended(pe.variables_json, 0), hashtextextended(pe.snapshot_json, 0),
	pe.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, pe.advance_centimes)`

// liveMemoLimit bounds the memo: past it, it starts over.
const liveMemoLimit = 200_000

type liveResult struct {
	digest      string
	engineGross int64
	calculated  bool      // calc filled (the masse brute alone does not need it)
	calc        entryCalc // calc.ok false: the engine refused the entry
}

type liveCalcMemo struct {
	mu      sync.Mutex
	entries map[string]liveResult
}

func liveKey(period, employeeID string) string { return period + "|" + employeeID }

func (memo *liveCalcMemo) get(key, digest string, needCalc bool) (liveResult, bool) {
	memo.mu.Lock()
	defer memo.mu.Unlock()
	result, ok := memo.entries[key]
	return result, ok && result.digest == digest && (result.calculated || !needCalc)
}

func (memo *liveCalcMemo) put(key string, result liveResult) {
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if memo.entries == nil || len(memo.entries) >= liveMemoLimit {
		memo.entries = map[string]liveResult{}
	}
	memo.entries[key] = result
}

// liveResultOf computes what the masse brute and the trends need of a live
// (not frozen) entry, exactly as the walkers did inline.
func liveResultOf(employee payroll.Employee, digest string, needCalc bool) liveResult {
	result := liveResult{digest: digest, engineGross: engineGross(employee), calculated: needCalc}
	if !needCalc {
		return result
	}
	if row, err := payroll.Calculate(employee); err == nil {
		result.calc.fill(row)
	}
	return result
}

// uncachedEntry is one entry without a valid calc_* cache, as the period
// totals see it: a frozen entry (snapshot in use) comes with its decoded
// employee and snapshot, a live one with its memoised engine result.
type uncachedEntry struct {
	period       string
	frozen       bool
	employee     payroll.Employee // frozen entries only
	snapshotJSON string           // frozen entries only
	live         liveResult       // live entries only
}

// walkUncachedResults walks the entries without a valid calc_* cache
// (pe.calc_rev differs from args[0]) matching filter, for the period totals: live
// entries whose inputs are unchanged since an earlier call come from the memo
// (only their digest is read), the others are read, decoded and calculated
// (the full calculation only when needCalc; the masse brute needs the gross).
func (store *Store) walkUncachedResults(ctx context.Context, filter string, args []any, needCalc bool, yield func(uncachedEntry)) error {
	type ref struct{ period, id, digest string }
	rows, err := store.q().QueryContext(ctx, `SELECT pe.period, pe.employee_id, `+liveDigestSQL+`, length(pe.snapshot_json) > 0
		FROM payroll_entries pe `+periodAliasJoin+` JOIN employees e ON e.id = `+periodLineOwner+`
		WHERE `+uncachedPredicate+filter, uncachedArgs(args)...)
	if err != nil {
		return err
	}
	var hits []uncachedEntry
	var missing []ref
	for rows.Next() {
		var entry ref
		var hasSnapshot bool
		if err := rows.Scan(&entry.period, &entry.id, &entry.digest, &hasSnapshot); err != nil {
			rows.Close()
			return err
		}
		if !hasSnapshot {
			if result, ok := store.live.get(liveKey(entry.period, entry.id), entry.digest, needCalc); ok {
				hits = append(hits, uncachedEntry{period: entry.period, live: result})
				continue
			}
		}
		missing = append(missing, entry)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	read := func(extra string, extraArgs []any) error {
		return store.walkUncachedDigested(ctx, filter+extra, append(append([]any{}, args...), extraArgs...),
			func(period string, employee payroll.Employee, snapshotJSON, digest string, frozen bool) {
				if frozen {
					yield(uncachedEntry{period: period, frozen: true, employee: employee, snapshotJSON: snapshotJSON})
					return
				}
				result := liveResultOf(employee, digest, needCalc)
				store.live.put(liveKey(period, employee.ID), result)
				yield(uncachedEntry{period: period, live: result})
			})
	}
	switch {
	case len(missing) == 0:
	case len(missing)*2 > len(missing)+len(hits):
		// Mostly new: read everything again rather than a long key list.
		return read("", nil)
	default:
		for start := 0; start < len(missing); start += batchRows {
			chunk := missing[start:min(start+batchRows, len(missing))]
			pairs := make([]string, len(chunk))
			pairArgs := make([]any, 0, 2*len(chunk))
			for i, entry := range chunk {
				pairs[i] = `(?::text, ?::text)`
				pairArgs = append(pairArgs, entry.period, entry.id)
			}
			if err := read(` AND (pe.period, pe.employee_id) IN (`+strings.Join(pairs, ", ")+`)`, pairArgs); err != nil {
				return err
			}
		}
	}
	for _, entry := range hits {
		yield(entry)
	}
	return nil
}

// walkUncachedDigested decodes the entries without a valid cache matching
// filter exactly as the period readers do, each with its digest (read in the
// same row, so a result is always memoised under its own inputs).
func (store *Store) walkUncachedDigested(ctx context.Context, filter string, args []any,
	yield func(period string, employee payroll.Employee, snapshotJSON, digest string, frozen bool)) error {
	rows, err := store.q().QueryContext(ctx, `SELECT pe.period, pe.employee_id, e.first_name, e.last_name, e.cin, e.cnss, e.rib,
		pe.days_worked, pe.dependants, pe.gross_centimes, pe.exempt_centimes, pe.advance_centimes,
		e.hire_date, e.job_title, e.site_id, e.profile_json, pe.variables_json, pe.snapshot_json, `+liveDigestSQL+`
		FROM payroll_entries pe `+periodAliasJoin+` JOIN employees e ON e.id = `+periodLineOwner+`
		WHERE `+uncachedPredicate+filter, uncachedArgs(args)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var employee payroll.Employee
		var month, profileJSON, variablesJSON, snapshotJSON, digest string
		if err := rows.Scan(&month, &employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN,
			&employee.CNSS, &employee.RIB, &employee.DaysWorked, &employee.Dependants,
			&employee.GrossCentimes, &employee.ExemptCentimes, &employee.AdvanceCentimes,
			&employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON, &variablesJSON, &snapshotJSON, &digest); err != nil {
			return err
		}
		frozen := snapshotInUse(employee.ID, snapshotJSON)
		decodePeriodEmployee(&employee, month, profileJSON, variablesJSON, snapshotJSON)
		yield(month, employee, snapshotJSON, digest, frozen)
	}
	return rows.Err()
}
