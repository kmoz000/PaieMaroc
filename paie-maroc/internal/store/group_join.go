package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Joining a sync group with a database that already holds data.
//
// The joining poste chooses, before it joins, between:
//   - « migrer » : its data becomes its own site(s) in the group. When the
//     group admits it, the data is parked in a verified snapshot, the
//     synchronised tables are emptied, the group's chain is applied, then the
//     parked data is merged back with remapped site ids. Employees, talents
//     whose id already exists in the group are never overwritten: they are
//     reported and stay in the snapshot;
//   - « repartir » : the synchronised tables are emptied (after a verified
//     snapshot) and the group's chain fills them.
//
// Local-only data is never touched: user accounts, time-clock devices and
// their sync state, MCP keys, the matricule counters and installation code,
// local preferences (app_settings other than the shared configuration), the
// change log.

// groupJoinClearTables are emptied before the group's chain is applied
// (children first; TRUNCATE without CASCADE: an unexpected reference fails
// instead of emptying a table that is not listed).
var groupJoinClearTables = []string{
	"payroll_entries", "navette_entries", "employee_leaves", "attendance_punch_changes",
	"attendance_punches", "attendance_employee_links", "employee_changes", "hr_document_log", "employee_documents",
	"annual_reminder_marks", "talent_onboarding", "talents", "payroll_periods", "employees",
	"sites", "sync_conflicts", "relay_installation_codes", "relay_user_directory",
}

// groupJoinSharedSettings are the app_settings rows the group shares (company,
// document models, numbering scheme, site identities): emptied with the data.
var groupJoinSharedSettings = []string{"company", "letterhead", "doc_templates", "matricule_scheme", "site_identities"}

// JoinSiteCount is one local site and its number of employees.
type JoinSiteCount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Employees int64  `json:"employees"`
}

// JoinInventory is what this poste holds before it joins a group.
type JoinInventory struct {
	Employees      int64           `json:"employees"`
	Periods        int64           `json:"periods"`
	PayrollEntries int64           `json:"payrollEntries"`
	Navette        int64           `json:"navette"`
	Leaves         int64           `json:"leaves"`
	Punches        int64           `json:"punches"`
	Talents        int64           `json:"talents"`
	Sites          []JoinSiteCount `json:"sites"`
	// HasData: something would be replaced or merged (accounts and settings
	// alone do not count).
	HasData bool `json:"hasData"`
}

// GroupJoinInventory counts the local data a join would migrate or replace.
func (store *Store) GroupJoinInventory(ctx context.Context) (JoinInventory, error) {
	var inv JoinInventory
	err := store.q().QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM employees), (SELECT count(*) FROM payroll_periods),
		(SELECT count(*) FROM payroll_entries), (SELECT count(*) FROM navette_entries),
		(SELECT count(*) FROM employee_leaves), (SELECT count(*) FROM attendance_punches),
		(SELECT count(*) FROM talents)`).Scan(&inv.Employees, &inv.Periods, &inv.PayrollEntries,
		&inv.Navette, &inv.Leaves, &inv.Punches, &inv.Talents)
	if err != nil {
		return JoinInventory{}, fmt.Errorf("inventaire des données: %w", err)
	}
	rows, err := store.q().QueryContext(ctx, `SELECT s.id, s.name, (SELECT count(*) FROM employees e WHERE e.site_id = s.id)
		FROM sites s ORDER BY s.id`)
	if err != nil {
		return JoinInventory{}, fmt.Errorf("inventaire des sites: %w", err)
	}
	defer rows.Close()
	inv.Sites = []JoinSiteCount{}
	for rows.Next() {
		var site JoinSiteCount
		if err := rows.Scan(&site.ID, &site.Name, &site.Employees); err != nil {
			return JoinInventory{}, err
		}
		inv.Sites = append(inv.Sites, site)
	}
	if err := rows.Err(); err != nil {
		return JoinInventory{}, err
	}
	inv.HasData = inv.Employees+inv.Periods+inv.Navette+inv.Leaves+inv.Punches+inv.Talents > 0
	return inv, nil
}

// JoinClearResult is what ClearForGroupJoin did besides emptying the tables.
type JoinClearResult struct {
	// DroppedOutbox: local changes queued for the group just before (they are
	// in the parked snapshot).
	DroppedOutbox int64 `json:"droppedOutbox"`
	// Replace only: site-limited accounts paused and site-limited MCP keys
	// revoked (their site ids would now name the group's sites).
	PausedUsers []string `json:"pausedUsers"`
	RevokedKeys []string `json:"revokedKeys"`
}

// ClearForGroupJoin empties the synchronised tables in one transaction and
// puts the default site back. No event of room may have been applied yet
// (a fresh membership): otherwise nothing is done. replace also pauses the
// site-limited accounts and revokes the site-limited MCP keys.
func (store *Store) ClearForGroupJoin(ctx context.Context, room string, replace bool) (JoinClearResult, error) {
	result := JoinClearResult{PausedUsers: []string{}, RevokedKeys: []string{}}
	err := store.withPgx(ctx, func(conn *pgx.Conn) error {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaLockKey); err != nil {
			return err
		}
		var applied int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM relay_cursor WHERE room_id = $1 AND seq > 0`, room).Scan(&applied); err != nil {
			return fmt.Errorf("état de synchronisation: %w", err)
		}
		if applied > 0 {
			return errors.New("des événements du groupe sont déjà appliqués : vidage refusé")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM relay_outbox WHERE room_id = $1`, room)
		if err != nil {
			return fmt.Errorf("modifications en attente: %w", err)
		}
		result.DroppedOutbox = tag.RowsAffected()
		if replace {
			if result.PausedUsers, err = collectStrings(ctx, tx, `UPDATE users SET paused = 1
				WHERE role <> 'admin' AND paused = 0 AND site_ids NOT IN ('["*"]', '', '[]') RETURNING username`); err != nil {
				return fmt.Errorf("comptes limités à des sites: %w", err)
			}
			if result.RevokedKeys, err = collectStrings(ctx, tx, `UPDATE mcp_keys SET revoked_at = to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
				WHERE revoked_at = '' AND site_ids <> '' AND site_ids <> '*' RETURNING name`); err != nil {
				return fmt.Errorf("clés MCP limitées à des sites: %w", err)
			}
		}
		quoted := make([]string, len(groupJoinClearTables))
		for i, table := range groupJoinClearTables {
			quoted[i] = pgx.Identifier{table}.Sanitize()
		}
		if _, err := tx.Exec(ctx, `TRUNCATE `+strings.Join(quoted, ", ")); err != nil {
			return fmt.Errorf("vidage des tables synchronisées: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app_settings WHERE key = ANY($1)`, groupJoinSharedSettings); err != nil {
			return fmt.Errorf("paramètres partagés: %w", err)
		}
		if _, err := tx.Exec(ctx, reseedSageDefaults); err != nil {
			return fmt.Errorf("paramètres Sage: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sites (id, name, address, is_local, use_wireguard, enabled)
			VALUES ('SITE-01', 'Siège principal', '', 1, 1, 1) ON CONFLICT (id) DO NOTHING`); err != nil {
			return fmt.Errorf("site par défaut: %w", err)
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return JoinClearResult{}, err
	}
	return result, nil
}

func collectStrings(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- site map

var joinSiteIDPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,31}$`)

// NormalizeJoinSiteID upper-cases a site id typed by the user; "" stays "".
func NormalizeJoinSiteID(id string) (string, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return "", nil
	}
	if !joinSiteIDPattern.MatchString(id) || id == "ALL" || id == "*" {
		return "", fmt.Errorf("identifiant de site invalide : %s (lettres, chiffres et tirets, ex. SITE-04)", id)
	}
	return id, nil
}

// JoinSiteRemap is one local site and the group site it becomes.
type JoinSiteRemap struct {
	From string `json:"from"`
	To   string `json:"to"`
	Name string `json:"name"`
	// Existing: To is a site the group already had (a branch's own site).
	Existing bool `json:"existing"`
}

// PlanJoinSites maps every local site to a group site. claim is this poste's
// group claim ("*" or a comma list). primary is the local site whose data
// becomes the target site (targetID / targetName chosen by the user, both
// optional). With an all-sites claim no local site ever lands on a site the
// group already has: a colliding id takes the next free SITE-NN. A limited
// claim (branch) collapses every local site into the target, which must be
// one of the claimed sites (the first one otherwise).
func PlanJoinSites(local []JoinSiteCount, groupSites []string, claim, primary, targetID, targetName string) ([]JoinSiteRemap, error) {
	if len(local) == 0 {
		return nil, nil
	}
	taken := map[string]bool{}
	for _, id := range groupSites {
		taken[strings.ToUpper(id)] = true
	}
	claim = strings.TrimSpace(claim)
	if claim == "" {
		return nil, errors.New("sites de ce poste inconnus : migration refusée")
	}
	sorted := append([]JoinSiteCount(nil), local...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if (sorted[i].ID == primary) != (sorted[j].ID == primary) {
			return sorted[i].ID == primary
		}
		return sorted[i].ID < sorted[j].ID
	})
	var remaps []JoinSiteRemap
	if claim != "*" {
		var allowed []string
		for _, id := range strings.Split(claim, ",") {
			if id = strings.ToUpper(strings.TrimSpace(id)); id != "" {
				allowed = append(allowed, id)
			}
		}
		if len(allowed) == 0 {
			return nil, errors.New("sites de ce poste inconnus : migration refusée")
		}
		to := allowed[0]
		for _, id := range allowed {
			if id == targetID {
				to = id
			}
		}
		for i, site := range sorted {
			name := site.Name
			if i == 0 && strings.TrimSpace(targetName) != "" {
				name = strings.TrimSpace(targetName)
			}
			remaps = append(remaps, JoinSiteRemap{From: site.ID, To: to, Name: name, Existing: taken[to]})
		}
		return remaps, nil
	}
	used := map[string]bool{}
	next := func() string {
		highest := 0
		for id := range taken {
			highest = max(highest, siteNumber(id))
		}
		for id := range used {
			highest = max(highest, siteNumber(id))
		}
		for _, site := range local {
			highest = max(highest, siteNumber(site.ID))
		}
		return fmt.Sprintf("SITE-%02d", highest+1)
	}
	for i, site := range sorted {
		want, name := site.ID, site.Name
		if i == 0 {
			if targetID != "" {
				want = targetID
			}
			if strings.TrimSpace(targetName) != "" {
				name = strings.TrimSpace(targetName)
			}
		}
		if taken[want] || used[want] {
			want = next()
		}
		used[want] = true
		remaps = append(remaps, JoinSiteRemap{From: site.ID, To: want, Name: name})
	}
	return remaps, nil
}

func siteNumber(id string) int {
	id = strings.ToUpper(id)
	if !strings.HasPrefix(id, "SITE-") {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, "SITE-"))
	if err != nil {
		return 0
	}
	return n
}

// ---------------------------------------------------------------- merge

// JoinCollision is a parked record that was not merged because its id already
// exists in the group (it stays in the snapshot).
type JoinCollision struct {
	Kind string `json:"kind"` // employee, talent
	ID   string `json:"id"`
	Name string `json:"name"`
	// Field: "id" (same matricule), or "cin", "cnss", "rib" (same identifier
	// as the group's employee With: every member would refuse the record).
	Field string `json:"field"`
	With  string `json:"with"`
}

// JoinMergeReport is the outcome of a migration.
type JoinMergeReport struct {
	Sites      []JoinSiteRemap  `json:"sites"`
	Counts     map[string]int64 `json:"counts"`
	Collisions []JoinCollision  `json:"collisions"`
	// Skipped counts parked rows left out per table (they belong to a
	// colliding record, or their month already exists in the group).
	Skipped map[string]int64 `json:"skipped"`
	// Employees, Talents and Periods merged (ids), for publishing.
	Employees []string `json:"employees"`
	Talents   []string `json:"talents"`
	Periods   []string `json:"periods"`
	// MonthsKept: months the group already had with another status (closed
	// here and draft there, or the reverse): the local month's entries are
	// left out (they stay in the snapshot).
	MonthsKept []string `json:"monthsKept"`
}

// JoinMergeInput drives MergeParkedJoinData.
type JoinMergeInput struct {
	Path       string // the parked (verified) snapshot
	Room       string
	Claim      string
	Primary    string
	TargetID   string
	TargetName string
}

// MergeParkedJoinData merges the parked local data back into the database
// that now holds the group's data, in one transaction. Nothing of the group is
// overwritten: rows whose key exists are left out and reported.
func (store *Store) MergeParkedJoinData(ctx context.Context, input JoinMergeInput) (JoinMergeReport, error) {
	report := JoinMergeReport{Counts: map[string]int64{}, Skipped: map[string]int64{}, Collisions: []JoinCollision{},
		Employees: []string{}, Talents: []string{}, Periods: []string{}, MonthsKept: []string{}}
	var header backupHeader
	if err := readDump(input.Path, func(h backupHeader) error { header = h; return errStopDump }, nil); !errors.Is(err, errStopDump) {
		return report, fmt.Errorf("lecture des données mises de côté: %w", err)
	}
	err := store.withPgx(ctx, func(conn *pgx.Conn) error {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaLockKey); err != nil {
			return err
		}
		merger := &joinMerger{tx: tx, report: &report, columns: map[string]map[string]string{},
			employees: map[string]bool{}, talents: map[string]bool{}, punches: map[int64]int64{}}
		if err := merger.prepare(ctx, header, input); err != nil {
			return err
		}
		var current string
		var buffered [][]any
		var table *backupTable
		flush := func() error {
			if table == nil {
				return nil
			}
			err := merger.table(ctx, table, buffered)
			buffered, table = nil, nil
			return err
		}
		err = readDump(input.Path, func(backupHeader) error { return nil }, func(t *backupTable, values []any) error {
			if t.Name != current {
				if err := flush(); err != nil {
					return err
				}
				current = t.Name
			}
			table = t
			buffered = append(buffered, values)
			return nil
		})
		if err == nil {
			err = flush()
		}
		if err != nil {
			return err
		}
		if err := merger.remapSiteLists(ctx); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return JoinMergeReport{}, fmt.Errorf("migration des données locales: %w", err)
	}
	return report, nil
}

type joinMerger struct {
	tx        pgx.Tx
	report    *JoinMergeReport
	columns   map[string]map[string]string // table -> column -> data type
	siteMap   map[string]string
	newSites  map[string]JoinSiteRemap
	employees map[string]bool // parked employees merged
	talents   map[string]bool
	punches   map[int64]int64 // parked punch id -> new id
	periods   map[string]bool // months the group had, and those merged
	// groupStatus: status of the group's months; localStatus: of the parked ones.
	groupStatus map[string]string
	localStatus map[string]string
	newPeriods  map[string]bool
	devices     map[int64]bool
	users       map[int64]bool
}

// prepare reads the parked sites and the group's state, then plans the sites.
func (m *joinMerger) prepare(ctx context.Context, header backupHeader, input JoinMergeInput) error {
	var local []JoinSiteCount
	sitesTable := header.table("sites")
	employeesTable := header.table("employees")
	counts := map[string]int64{}
	if employeesTable != nil {
		siteCol := indexOf(employeesTable.Columns, "site_id")
		if siteCol >= 0 {
			if err := readDump(input.Path, func(backupHeader) error { return nil }, func(t *backupTable, values []any) error {
				if t.Name == "employees" {
					site, _ := coerce(values[siteCol], "text")
					text, _ := site.(string)
					counts[normalizeJoinSite(text)]++
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}
	seen := map[string]bool{}
	if sitesTable != nil {
		idCol, nameCol := indexOf(sitesTable.Columns, "id"), indexOf(sitesTable.Columns, "name")
		if err := readDump(input.Path, func(backupHeader) error { return nil }, func(t *backupTable, values []any) error {
			if t.Name != "sites" || idCol < 0 {
				return nil
			}
			id, _ := coerce(values[idCol], "text")
			name := ""
			if nameCol >= 0 {
				value, _ := coerce(values[nameCol], "text")
				name, _ = value.(string)
			}
			text := normalizeJoinSite(fmt.Sprint(id))
			seen[text] = true
			local = append(local, JoinSiteCount{ID: text, Name: name, Employees: counts[text]})
			return nil
		}); err != nil {
			return err
		}
	}
	for id, count := range counts {
		if !seen[id] {
			local = append(local, JoinSiteCount{ID: id, Name: id, Employees: count})
		}
	}
	// Keep only sites that hold data, plus the primary; an empty default site
	// is not carried into the group.
	var withData []JoinSiteCount
	for _, site := range local {
		if site.Employees > 0 || site.ID == input.Primary {
			withData = append(withData, site)
		}
	}
	if len(withData) == 0 && len(local) > 0 {
		withData = local[:1]
	}
	groupSites, err := m.strings(ctx, `SELECT id FROM sites`)
	if err != nil {
		return err
	}
	// The default site inserted when the tables were emptied is not a group site
	// unless the group published it.
	primary := input.Primary
	if primary == "" {
		primary = primaryJoinSite(withData)
	}
	remaps, err := PlanJoinSites(withData, groupSites, input.Claim, primary, input.TargetID, input.TargetName)
	if err != nil {
		return err
	}
	m.siteMap, m.newSites = map[string]string{}, map[string]JoinSiteRemap{}
	for _, remap := range remaps {
		m.siteMap[remap.From] = remap.To
		if _, ok := m.newSites[remap.To]; !ok {
			m.newSites[remap.To] = remap
		}
	}
	// Sites without data still map somewhere (users may list them).
	fallback := ""
	if len(remaps) > 0 {
		fallback = remaps[0].To
	}
	for _, site := range local {
		if _, ok := m.siteMap[site.ID]; !ok {
			m.siteMap[site.ID] = fallback
		}
	}
	m.report.Sites = remaps
	m.periods, m.groupStatus, m.localStatus, m.newPeriods = map[string]bool{}, map[string]string{}, map[string]string{}, map[string]bool{}
	rows, err := m.tx.Query(ctx, `SELECT period, status FROM payroll_periods`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var period, status string
		if err := rows.Scan(&period, &status); err != nil {
			rows.Close()
			return err
		}
		m.periods[period], m.groupStatus[period] = true, status
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	m.devices, m.users = map[int64]bool{}, map[int64]bool{}
	for _, q := range []struct {
		sql  string
		into map[int64]bool
	}{{`SELECT id FROM attendance_devices`, m.devices}, {`SELECT id FROM users`, m.users}} {
		rows, err := m.tx.Query(ctx, q.sql)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			q.into[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func primaryJoinSite(sites []JoinSiteCount) string {
	best := ""
	var most int64 = -1
	for _, site := range sites {
		if site.Employees > most || (site.Employees == most && site.ID < best) {
			best, most = site.ID, site.Employees
		}
	}
	return best
}

func normalizeJoinSite(id string) string {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return "SITE-01"
	}
	return id
}

func (m *joinMerger) strings(ctx context.Context, sql string) ([]string, error) {
	rows, err := m.tx.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func (m *joinMerger) types(ctx context.Context, table string) (map[string]string, error) {
	if types, ok := m.columns[table]; ok {
		return types, nil
	}
	columns, err := tableColumns(ctx, m.tx, table)
	if err != nil {
		return nil, err
	}
	types := make(map[string]string, len(columns))
	for _, column := range columns {
		types[column.name] = column.dataType
	}
	m.columns[table] = types
	return types, nil
}

// joinRow is one parked row by column name.
type joinRow map[string]any

func (row joinRow) text(name string) string {
	value, ok := row[name]
	if !ok || value == nil {
		return ""
	}
	coerced, err := coerce(value, "text")
	if err != nil {
		return ""
	}
	text, _ := coerced.(string)
	return text
}

func (row joinRow) int(name string) (int64, bool) {
	value, ok := row[name]
	if !ok || value == nil {
		return 0, false
	}
	coerced, err := coerce(value, "bigint")
	if err != nil {
		return 0, false
	}
	number, ok := coerced.(int64)
	return number, ok
}

func (m *joinMerger) site(id string) string {
	if to, ok := m.siteMap[normalizeJoinSite(id)]; ok && to != "" {
		return to
	}
	return id
}

// table merges one parked table.
func (m *joinMerger) table(ctx context.Context, table *backupTable, values [][]any) error {
	rows := make([]joinRow, 0, len(values))
	for _, value := range values {
		row := make(joinRow, len(table.Columns))
		for i, column := range table.Columns {
			row[column] = value[i]
		}
		rows = append(rows, row)
	}
	skip := func(n int64) { m.report.Skipped[table.Name] += n }
	switch table.Name {
	case "sites":
		for _, row := range rows {
			from := normalizeJoinSite(row.text("id"))
			to, ok := m.siteMap[from]
			remap, created := m.newSites[to]
			if !ok || !created || remap.From != from {
				continue // collapsed into another site, or no data
			}
			if remap.Existing {
				continue // the group's own row is kept
			}
			row["id"], row["name"], row["sync_token"], row["sync_endpoint"] = to, remap.Name, "", ""
			inserted, err := m.insert(ctx, "sites", row, nil, `ON CONFLICT (id) DO NOTHING`)
			if err != nil {
				return err
			}
			m.report.Counts["sites"] += inserted
		}
		// Collapsed targets whose own local row was not first: create them.
		for to, remap := range m.newSites {
			if remap.Existing {
				continue
			}
			if _, err := m.tx.Exec(ctx, `INSERT INTO sites (id, name, address, is_local, use_wireguard, enabled)
				VALUES ($1, $2, '', 0, 1, 1) ON CONFLICT (id) DO NOTHING`, to, remap.Name); err != nil {
				return fmt.Errorf("site %s: %w", to, err)
			}
		}
	case "employees":
		existing, err := m.existing(ctx, `SELECT id FROM employees`)
		if err != nil {
			return err
		}
		for _, row := range rows {
			id := row.text("id")
			name := strings.TrimSpace(row.text("first_name") + " " + row.text("last_name"))
			if existing[id] {
				m.report.Collisions = append(m.report.Collisions, JoinCollision{Kind: "employee", ID: id, Name: name, Field: "id", With: id})
				skip(1)
				continue
			}
			// The members apply employees through the identifier checks
			// (checkUniqueIdentifiers): a CIN, CNSS number or RIB already used
			// in the group would be refused everywhere else.
			field, with, err := m.identifierOwner(ctx, row)
			if err != nil {
				return err
			}
			if with != "" {
				m.report.Collisions = append(m.report.Collisions, JoinCollision{Kind: "employee", ID: id, Name: name, Field: field, With: with})
				skip(1)
				continue
			}
			row["site_id"] = m.site(row.text("site_id"))
			if _, err := m.insert(ctx, "employees", row, nil, ""); err != nil {
				return err
			}
			m.employees[id] = true
			m.report.Employees = append(m.report.Employees, id)
			m.report.Counts["employees"]++
		}
	case "payroll_periods":
		sort.Slice(rows, func(i, j int) bool { return rows[i].text("period") < rows[j].text("period") })
		for _, row := range rows {
			period := row.text("period")
			m.localStatus[period] = row.text("status")
			if m.periods[period] {
				// The group's month is kept; the parked entries join it only when
				// both are drafts.
				if m.groupStatus[period] != m.localStatus[period] || m.localStatus[period] != PeriodDraft {
					m.report.MonthsKept = append(m.report.MonthsKept, period)
				}
				continue
			}
			if from := row.text("copied_from"); from != "" && !m.periods[from] {
				row["copied_from"] = nil
			}
			if _, err := m.insert(ctx, "payroll_periods", row, nil, `ON CONFLICT (period) DO NOTHING`); err != nil {
				return err
			}
			m.periods[period], m.newPeriods[period] = true, true
			m.report.Periods = append(m.report.Periods, period)
			m.report.Counts["payroll_periods"]++
		}
	case "payroll_entries", "employee_leaves", "employee_changes", "hr_document_log", "annual_reminder_marks", "employee_documents":
		drop := map[string]bool{}
		conflict := ""
		switch table.Name {
		case "employee_leaves", "employee_changes", "hr_document_log":
			drop["id"] = true
			if table.Name == "hr_document_log" {
				conflict = `ON CONFLICT DO NOTHING`
			}
		default:
			conflict = `ON CONFLICT DO NOTHING`
		}
		for _, row := range rows {
			if !m.employees[row.text("employee_id")] {
				skip(1)
				continue
			}
			if table.Name == "payroll_entries" && !m.entryMonthOpen(row.text("period")) {
				skip(1)
				continue
			}
			inserted, err := m.insert(ctx, table.Name, row, drop, conflict)
			if err != nil {
				return err
			}
			m.report.Counts[table.Name] += inserted
		}
	case "navette_entries":
		for _, row := range rows {
			if !m.employees[row.text("employee_id")] {
				skip(1)
				continue
			}
			row["site_id"] = m.site(row.text("site_id"))
			inserted, err := m.insert(ctx, table.Name, row, nil, `ON CONFLICT DO NOTHING`)
			if err != nil {
				return err
			}
			m.report.Counts[table.Name] += inserted
		}
	case "attendance_employee_links":
		for _, row := range rows {
			device, ok := row.int("device_id")
			if !m.employees[row.text("employee_id")] || !ok || !m.devices[device] {
				skip(1)
				continue
			}
			inserted, err := m.insert(ctx, table.Name, row, nil, `ON CONFLICT DO NOTHING`)
			if err != nil {
				return err
			}
			m.report.Counts[table.Name] += inserted
		}
	case "attendance_punches":
		for _, row := range rows {
			employee := row.text("employee_id")
			if employee != "" && !m.employees[employee] {
				skip(1)
				continue
			}
			if employee == "" {
				row["employee_id"] = nil
			}
			if device, ok := row.int("device_id"); ok && !m.devices[device] {
				row["device_id"] = nil
			}
			old, _ := row.int("id")
			id, err := m.insertReturning(ctx, table.Name, row, map[string]bool{"id": true}, `ON CONFLICT DO NOTHING`)
			if err != nil {
				return err
			}
			if id == 0 {
				skip(1)
				continue
			}
			m.punches[old] = id
			m.report.Counts[table.Name]++
		}
	case "attendance_punch_changes":
		for _, row := range rows {
			old, _ := row.int("punch_id")
			user, _ := row.int("changed_by")
			id, ok := m.punches[old]
			if !ok || !m.users[user] {
				skip(1)
				continue
			}
			row["punch_id"] = id
			if _, err := m.insert(ctx, table.Name, row, map[string]bool{"id": true}, ""); err != nil {
				return err
			}
			m.report.Counts[table.Name]++
		}
	case "talents":
		existing, err := m.existing(ctx, `SELECT id FROM talents`)
		if err != nil {
			return err
		}
		for _, row := range rows {
			id := row.text("id")
			if existing[id] {
				m.report.Collisions = append(m.report.Collisions, JoinCollision{Kind: "talent", ID: id,
					Name: strings.TrimSpace(row.text("first_name") + " " + row.text("last_name"))})
				skip(1)
				continue
			}
			row["site_id"] = m.site(row.text("site_id"))
			if _, err := m.insert(ctx, "talents", row, nil, ""); err != nil {
				return err
			}
			m.talents[id] = true
			m.report.Talents = append(m.report.Talents, id)
			m.report.Counts["talents"]++
		}
	case "talent_onboarding":
		for _, row := range rows {
			if !m.talents[row.text("talent_id")] {
				skip(1)
				continue
			}
			inserted, err := m.insert(ctx, table.Name, row, nil, `ON CONFLICT DO NOTHING`)
			if err != nil {
				return err
			}
			m.report.Counts[table.Name] += inserted
		}
	case "app_settings":
		for _, row := range rows {
			key := row.text("key")
			if !slicesContains(groupJoinSharedSettings, key) {
				continue // local rows were never emptied
			}
			if key == "site_identities" {
				row["value_json"] = m.remapSiteKeys(row.text("value_json"))
			}
			// The group's configuration wins; the local one fills what it lacks.
			inserted, err := m.insert(ctx, table.Name, row, nil, `ON CONFLICT (key) DO NOTHING`)
			if err != nil {
				return err
			}
			m.report.Counts["app_settings"] += inserted
		}
	}
	return nil
}

// entryMonthOpen: parked entries of a month are merged when the month came
// from here, or when the group's and the local month are both drafts.
func (m *joinMerger) entryMonthOpen(period string) bool {
	if m.newPeriods[period] {
		return true
	}
	return m.periods[period] && m.groupStatus[period] == PeriodDraft && m.localStatus[period] == PeriodDraft
}

// identifierOwner returns the employee of the base that already uses the
// parked row's CIN, CNSS number or RIB (as checkUniqueIdentifiers compares).
func (m *joinMerger) identifierOwner(ctx context.Context, row joinRow) (string, string, error) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, row.text("rib"))
	checks := []struct{ column, value string }{
		{"cin", strings.ToUpper(strings.ReplaceAll(row.text("cin"), " ", ""))},
		{"cnss", strings.TrimSpace(row.text("cnss"))},
		{"rib", digits},
	}
	for _, check := range checks {
		if check.value == "" {
			continue
		}
		var owner string
		err := m.tx.QueryRow(ctx, `SELECT id FROM employees WHERE `+check.column+` = $1 LIMIT 1`, check.value).Scan(&owner)
		if err == nil {
			return check.column, owner, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", "", fmt.Errorf("contrôle d'unicité: %w", err)
		}
	}
	return "", "", nil
}

func slicesContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// remapSiteKeys renames the site keys of a JSON object (site identities).
func (m *joinMerger) remapSiteKeys(raw string) string {
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &object) != nil {
		return raw
	}
	out := make(map[string]json.RawMessage, len(object))
	for key, value := range object {
		to := key
		if mapped, ok := m.siteMap[normalizeJoinSite(key)]; ok && mapped != "" {
			to = mapped
		}
		if _, exists := out[to]; !exists || to == key {
			out[to] = value
		}
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return raw
	}
	return string(encoded)
}

func (m *joinMerger) existing(ctx context.Context, sql string) (map[string]bool, error) {
	ids, err := m.strings(ctx, sql)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// insertSQL builds the INSERT of one parked row (columns unknown to this
// schema and dropped ones are left out; values take the column types).
func (m *joinMerger) insertSQL(ctx context.Context, table string, row joinRow, drop map[string]bool, suffix string) (string, []any, error) {
	types, err := m.types(ctx, table)
	if err != nil {
		return "", nil, err
	}
	names := make([]string, 0, len(row))
	for name := range row {
		if _, ok := types[name]; ok && !drop[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	columns := make([]string, len(names))
	placeholders := make([]string, len(names))
	args := make([]any, len(names))
	for i, name := range names {
		value, err := coerce(row[name], types[name])
		if err != nil {
			return "", nil, fmt.Errorf("%s.%s: %w", table, name, err)
		}
		columns[i], placeholders[i], args[i] = pgx.Identifier{name}.Sanitize(), "$"+strconv.Itoa(i+1), value
	}
	sql := `INSERT INTO ` + pgx.Identifier{table}.Sanitize() + ` (` + strings.Join(columns, ", ") + `) VALUES (` +
		strings.Join(placeholders, ", ") + `) ` + suffix
	return sql, args, nil
}

func (m *joinMerger) insert(ctx context.Context, table string, row joinRow, drop map[string]bool, suffix string) (int64, error) {
	sql, args, err := m.insertSQL(ctx, table, row, drop, suffix)
	if err != nil {
		return 0, err
	}
	tag, err := m.tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", table, err)
	}
	return tag.RowsAffected(), nil
}

func (m *joinMerger) insertReturning(ctx context.Context, table string, row joinRow, drop map[string]bool, suffix string) (int64, error) {
	sql, args, err := m.insertSQL(ctx, table, row, drop, suffix)
	if err != nil {
		return 0, err
	}
	var id int64
	err = m.tx.QueryRow(ctx, sql+` RETURNING id`, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %w", table, err)
	}
	return id, nil
}

// remapSiteLists follows the site map in the site lists of user accounts and
// MCP keys (JSON arrays of site ids; "*" unchanged).
func (m *joinMerger) remapSiteLists(ctx context.Context) error {
	for _, table := range []string{"users", "mcp_keys"} {
		types, err := m.types(ctx, table)
		if err != nil {
			return err
		}
		if _, ok := types["site_ids"]; !ok {
			continue
		}
		if _, ok := types["id"]; !ok {
			continue
		}
		rows, err := m.tx.Query(ctx, `SELECT id::text, site_ids FROM `+pgx.Identifier{table}.Sanitize())
		if err != nil {
			return err
		}
		type update struct{ id, value string }
		var updates []update
		for rows.Next() {
			var id, raw string
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return err
			}
			var list []string
			comma := table == "mcp_keys"
			if comma {
				if strings.TrimSpace(raw) == "" {
					continue
				}
				list = strings.Split(raw, ",")
			} else if json.Unmarshal([]byte(raw), &list) != nil {
				continue
			}
			changed := false
			var out []string
			seen := map[string]bool{}
			for _, site := range list {
				to := site
				if mapped, ok := m.siteMap[normalizeJoinSite(site)]; ok && mapped != "" && site != "*" {
					to, changed = mapped, changed || mapped != site
				}
				if !seen[to] {
					seen[to] = true
					out = append(out, to)
				}
			}
			if changed {
				if comma {
					updates = append(updates, update{id, strings.Join(out, ",")})
				} else {
					encoded, _ := json.Marshal(out)
					updates = append(updates, update{id, string(encoded)})
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, u := range updates {
			if _, err := m.tx.Exec(ctx, `UPDATE `+pgx.Identifier{table}.Sanitize()+` SET site_ids = $1 WHERE id::text = $2`, u.value, u.id); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
	}
	return nil
}
