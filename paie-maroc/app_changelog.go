package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Modifications view (Paramètres › Modifications).
//
// WHAT THIS CAN AND CANNOT SHOW
// -----------------------------
// The relay chain is NOT persisted locally in a decoded form. The relay engine
// fetches events over the network, decrypts them in memory, applies them
// through StoreApplier, and then discards the decoded form; only the chain
// cursor (seq / hash / epoch, see internal/store/relay_state.go) is stored.
// Decrypting the chain for display would need the engine's per-domain keys,
// which are internal to internal/relaysync and must not be reached from here.
//
// So ListChangeLog does NOT replay the whole cross-clone chain. It surfaces the
// authored + timestamped change metadata that IS available read-only through
// existing app-layer readers, from two stores:
//
//   1. user_admin_audit (store.ListUserAdminAudit) — the account administration
//      log: commands issued here and commands received from other clones and
//      applied, each with its author label, UTC timestamp, operation, target
//      and status. Genuine who/what/when, but limited to the account-admin
//      domain, and shown only to the main (owner) instance (as RelayUserDirectory
//      does).
//   2. relay_outbox (store.RelayOutbox) — this clone's own changes queued to
//      propagate to the group, aggregated by kind and site. These carry a real
//      change kind and site, are local-origin and transient (deleted once sent)
//      and carry no timestamp.
//
// Other authored histories exist (employee_changes, attendance_punch_changes)
// but expose only per-entity readers (by employee / by punch), so they cannot
// feed a global list without a new store reader — out of scope here.
//
// No payroll value ever enters a summary: only change kinds, sites, account
// operations and non-secret labels. Change.Data (salaries, CIN, RIB, …) is
// never decoded into the view.

// ChangeLogFilter narrows the modifications list. Fields match the generated
// Wails model (all present); empty strings and a zero Limit mean "no filter".
type ChangeLogFilter struct {
	// Kind is a case-insensitive substring match on the row kind
	// (e.g. "employee.save", "user.reset").
	Kind string `json:"kind"`
	// Site is a case-insensitive exact match; rows with no site (account
	// operations) are excluded when a site is given.
	Site string `json:"site"`
	// Author is a case-insensitive substring match on the author label / kid.
	Author string `json:"author"`
	// Limit caps the rows returned (default 100, max 500).
	Limit int `json:"limit"`
	// Cursor is reserved: the underlying readers page by limit only, so
	// cursor-based pagination needs a new store reader (out of scope here).
	Cursor string `json:"cursor"`
}

// ChangeLogRow is one line of the modifications view.
type ChangeLogRow struct {
	// Seq is the relay chain sequence when known. The current sources carry no
	// chain sequence, so it is 0; use Source + At to order and identify rows.
	Seq int64 `json:"seq"`
	// Source is where the row came from: "account" (account-admin audit) or
	// "pending" (this clone's outbox, not yet sent).
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Site   string `json:"site"`
	// Author is the author kid when known ("" for account-admin audit, which
	// exposes only a label). AuthorLabel is the human-readable author.
	Author      string `json:"author"`
	AuthorLabel string `json:"authorLabel"`
	// At is an RFC3339 UTC timestamp, or "" when the source has none (pending).
	At      string `json:"at"`
	Summary string `json:"summary"`
}

// ListChangeLog returns the recent account-admin changes (across clones, main
// instance only) and this clone's pending local changes, newest first, filtered
// by the given filter. Read-only: it never mutates or emits to the relay chain.
// Administrators only.
func (app *App) ListChangeLog(filter ChangeLogFilter) ([]ChangeLogRow, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	// The account-admin audit is cross-clone and is served, like
	// RelayUserDirectory, only to the main (owner) instance. Any admin still
	// sees this clone's own pending outbox.
	_, _, _, mainErr := app.requireMainAdmin()
	includeAudit := mainErr == nil

	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	kindNeedle := strings.ToLower(strings.TrimSpace(filter.Kind))
	authorNeedle := strings.ToLower(strings.TrimSpace(filter.Author))
	siteWant := strings.ToUpper(strings.TrimSpace(filter.Site))

	rows := []ChangeLogRow{}

	// 1. Account administration audit (authored + timestamped, cross-clone).
	if includeAudit {
		audit, err := app.store.ListUserAdminAudit(app.ctx, 500)
		if err != nil {
			return nil, err
		}
		for _, entry := range audit {
			rows = append(rows, ChangeLogRow{
				Source:      "account",
				Kind:        "user." + strings.TrimSpace(entry.Op),
				AuthorLabel: strings.TrimSpace(entry.AuthorLabel),
				At:          changeLogUTC(entry.CreatedAt),
				Summary:     changeLogAuditSummary(entry),
			})
		}
	}

	// 2. This clone's own changes queued to propagate, aggregated by kind+site.
	status := app.relayStatus()
	if room := strings.TrimSpace(status.Room); room != "" {
		outbox, err := app.store.RelayOutbox(app.ctx, room, 500)
		if err != nil {
			return nil, err
		}
		type pendingKey struct{ kind, site string }
		counts := map[pendingKey]int{}
		order := []pendingKey{}
		for _, item := range outbox {
			var change relaysync.Change
			if json.Unmarshal(item.Change, &change) != nil {
				continue
			}
			site := changeLogSite(change)
			key := pendingKey{strings.TrimSpace(change.Kind), site}
			if _, seen := counts[key]; !seen {
				order = append(order, key)
			}
			counts[key]++
		}
		self := strings.TrimSpace(status.Kid)
		for _, key := range order {
			rows = append(rows, ChangeLogRow{
				Source:      "pending",
				Kind:        key.kind,
				Site:        key.site,
				Author:      self,
				AuthorLabel: strings.TrimSpace(status.Label),
				Summary:     fmt.Sprintf("%d modification(s) locale(s) en attente d'envoi au groupe", counts[key]),
			})
		}
	}

	// Filter.
	filtered := rows[:0]
	for _, row := range rows {
		if kindNeedle != "" && !strings.Contains(strings.ToLower(row.Kind), kindNeedle) {
			continue
		}
		if authorNeedle != "" &&
			!strings.Contains(strings.ToLower(row.AuthorLabel), authorNeedle) &&
			!strings.Contains(strings.ToLower(row.Author), authorNeedle) {
			continue
		}
		if siteWant != "" && strings.ToUpper(row.Site) != siteWant {
			continue
		}
		filtered = append(filtered, row)
	}
	rows = filtered

	// Newest first: an empty timestamp (a current, unsent change) sorts ahead
	// of any dated row. Stable so same-timestamp rows keep source order.
	sort.SliceStable(rows, func(i, j int) bool {
		return changeLogAfter(rows[i].At, rows[j].At)
	})

	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

// changeLogSite renders the site of a pending change: "*" for company-wide
// (common) kinds, the uppercased site otherwise ("" defaults to SITE-01).
func changeLogSite(change relaysync.Change) string {
	if relaysync.IsCommonKind(change.Kind) {
		return "*"
	}
	site := strings.ToUpper(strings.TrimSpace(change.Site))
	if site == "" || site == "*" {
		return "SITE-01"
	}
	return site
}

// changeLogAfter reports whether a sorts before b in newest-first order; an
// empty timestamp is treated as the newest (a pending, not-yet-sent change).
func changeLogAfter(a, b string) bool {
	if a == b {
		return false
	}
	if a == "" {
		return true
	}
	if b == "" {
		return false
	}
	return a > b // RFC3339 UTC is lexically ordered
}

// changeLogUTC normalises a stored timestamp to RFC3339 UTC. Stored *_at values
// use paie_now() "YYYY-MM-DD HH:MM:SS" in UTC; it also tolerates RFC3339 input.
func changeLogUTC(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if ts, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	return raw
}

// changeLogAuditSummary builds a non-secret one-line summary of an account
// command (no password, no payroll value ever flows through the audit).
func changeLogAuditSummary(entry store.UserAdminAuditEntry) string {
	origin := "Commande appliquée"
	if entry.Origin == "issued" {
		origin = "Commande émise"
	}
	target := strings.TrimSpace(entry.TargetLabel)
	if target == "" {
		target = strings.TrimSpace(entry.Username)
	}
	parts := []string{origin}
	if op := strings.TrimSpace(entry.Op); op != "" {
		parts = append(parts, op)
	}
	if target != "" {
		parts = append(parts, target)
	}
	if status := strings.TrimSpace(entry.Status); status != "" {
		parts = append(parts, "["+status+"]")
	}
	return strings.Join(parts, " · ")
}
