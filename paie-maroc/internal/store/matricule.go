package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Matricule numbering modes.
const (
	MatriculeAuto   = "auto"
	MatriculeManual = "manual"
)

// matriculeSchemeKey holds the numbering scheme in app_settings. In a sync
// group the scheme is set by the main site and relayed
// (matricule_scheme.save); each installation only adds its own installation
// code, kept locally under matriculeInstallationKey (never relayed as part of
// the scheme), so installations number in disjoint namespaces.
const matriculeSchemeKey = "matricule_scheme"

// matriculeInstallationKey holds this installation's code (local).
const matriculeInstallationKey = "matricule_installation_code"

// matriculeCounterPrefix + rendered prefix keys the next number of one
// namespace (prefix, site, installation and year included).
const matriculeCounterPrefix = "matricule_counter:"

// MatriculeScheme describes how new employees get their matricule:
// [prefix][sep][site code][sep][installation code][sep][year][sep]NNNN
// (empty segments are skipped). Numbers are counted per rendered prefix, so a
// per-site or per-year scheme restarts at Start for each site or year.
type MatriculeScheme struct {
	Mode      string `json:"mode"`
	Prefix    string `json:"prefix"`
	Separator string `json:"separator"`
	// SiteSegment adds the employee's site code (SiteCodes override, else the site ID).
	SiteSegment bool              `json:"siteSegment"`
	SiteCodes   map[string]string `json:"siteCodes"`
	// InstallationCode (optional) is unique per installation of a sync group:
	// two installations allowed to create employees for the same site can
	// then never generate the same matricule, even offline.
	InstallationCode string `json:"installationCode"`
	YearSegment      bool   `json:"yearSegment"`
	Width            int    `json:"width"`
	Start            int64  `json:"start"`
	// AllowEdit lets the user replace the proposed matricule by hand.
	AllowEdit bool `json:"allowEdit"`
}

// MatriculePreview is the next matricule the scheme would give (not reserved).
type MatriculePreview struct {
	Value    string `json:"value"`
	Mode     string `json:"mode"`
	Editable bool   `json:"editable"`
}

// DefaultMatriculeScheme reproduces the former client-side numbering
// (EMP-0001, EMP-0002…, editable).
func DefaultMatriculeScheme() MatriculeScheme {
	return MatriculeScheme{Mode: MatriculeAuto, Prefix: "EMP", Separator: "-", Width: 4, Start: 1, AllowEdit: true, SiteCodes: map[string]string{}}
}

var (
	matriculePrefixPattern = regexp.MustCompile(`^(?:[A-Z0-9][A-Z0-9._/-]{0,11})?$`)
	matriculeSitePattern   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._/-]{0,11}$`)
	matriculeInstallation  = regexp.MustCompile(`^[A-Z0-9]{0,6}$`)
	matriculeYearPrefix    = regexp.MustCompile(`^\d{4}-`)
)

// Normalize trims and upper-cases the scheme's text fields.
func (scheme MatriculeScheme) Normalize() MatriculeScheme {
	scheme.Mode = strings.ToLower(strings.TrimSpace(scheme.Mode))
	scheme.Prefix = strings.ToUpper(strings.TrimSpace(scheme.Prefix))
	scheme.Separator = strings.TrimSpace(scheme.Separator)
	scheme.InstallationCode = strings.ToUpper(strings.TrimSpace(scheme.InstallationCode))
	codes := make(map[string]string, len(scheme.SiteCodes))
	for site, code := range scheme.SiteCodes {
		site = strings.ToUpper(strings.TrimSpace(site))
		code = strings.ToUpper(strings.TrimSpace(code))
		if site != "" && code != "" {
			codes[site] = code
		}
	}
	scheme.SiteCodes = codes
	return scheme
}

// Validate checks the scheme before it is saved.
func (scheme MatriculeScheme) Validate() error {
	if scheme.Mode != MatriculeAuto && scheme.Mode != MatriculeManual {
		return errors.New("mode: choisissez « automatique » ou « manuel »")
	}
	if !matriculePrefixPattern.MatchString(scheme.Prefix) {
		return errors.New("prefix: 12 caractères au plus (A–Z, 0–9, . _ / -), en commençant par une lettre ou un chiffre")
	}
	switch scheme.Separator {
	case "", "-", "/", ".", "_":
	default:
		return errors.New("separator: séparateur autorisé : aucun, - / . _")
	}
	if !matriculeInstallation.MatchString(scheme.InstallationCode) {
		return errors.New("installationCode: 6 lettres ou chiffres au plus")
	}
	for site, code := range scheme.SiteCodes {
		if !matriculeSitePattern.MatchString(code) {
			return fmt.Errorf("siteCodes: code du site %s invalide (12 caractères au plus : A–Z, 0–9, . _ / -)", site)
		}
	}
	if scheme.Width < 1 || scheme.Width > 9 {
		return errors.New("width: le nombre de chiffres doit être compris entre 1 et 9")
	}
	if scheme.Start < 1 || scheme.Start > 999_999_999 {
		return errors.New("start: le premier numéro doit être compris entre 1 et 999 999 999")
	}
	return nil
}

// siteCode is the segment written for a site.
func (scheme MatriculeScheme) siteCode(siteID string) string {
	siteID = strings.ToUpper(strings.TrimSpace(siteID))
	if siteID == "" {
		siteID = "SITE-01"
	}
	if code := scheme.SiteCodes[siteID]; code != "" {
		return code
	}
	return siteID
}

// matriculeYear is the hire year when known, else the current year.
func matriculeYear(hireDate string, now time.Time) string {
	hireDate = strings.TrimSpace(hireDate)
	if matriculeYearPrefix.MatchString(hireDate) {
		return hireDate[:4]
	}
	return strconv.Itoa(now.Year())
}

// RenderPrefix returns everything before the number (separator included).
func (scheme MatriculeScheme) RenderPrefix(siteID, hireDate string, now time.Time) string {
	var segments []string
	if scheme.Prefix != "" {
		segments = append(segments, scheme.Prefix)
	}
	if scheme.SiteSegment {
		segments = append(segments, scheme.siteCode(siteID))
	}
	if scheme.InstallationCode != "" {
		segments = append(segments, scheme.InstallationCode)
	}
	if scheme.YearSegment {
		segments = append(segments, matriculeYear(hireDate, now))
	}
	if len(segments) == 0 {
		return ""
	}
	return strings.Join(segments, scheme.Separator) + scheme.Separator
}

// Render returns the full matricule for number n.
func (scheme MatriculeScheme) Render(prefix string, n int64) (string, error) {
	number := strconv.FormatInt(n, 10)
	if len(number) < scheme.Width {
		number = strings.Repeat("0", scheme.Width-len(number)) + number
	}
	id := prefix + number
	if issues := payroll.Validate(payroll.Employee{ID: id}); hasIDIssue(issues) {
		return "", fmt.Errorf("id: le matricule généré « %s » n'est pas valide (32 caractères au plus) : raccourcissez le préfixe ou le code site", id)
	}
	return id, nil
}

func hasIDIssue(issues []payroll.ValidationIssue) bool {
	for _, issue := range issues {
		if issue.Field == "id" {
			return true
		}
	}
	return false
}

// GetMatriculeScheme returns the saved scheme, or the default one.
func (store *Store) GetMatriculeScheme(ctx context.Context) (MatriculeScheme, error) {
	return matriculeSchemeFrom(ctx, store.q())
}

type matriculeRowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func matriculeSchemeFrom(ctx context.Context, db matriculeRowQuerier) (MatriculeScheme, error) {
	scheme := DefaultMatriculeScheme()
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, matriculeSchemeKey).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return scheme, fmt.Errorf("lecture numérotation des matricules: %w", err)
	default:
		if err := json.Unmarshal([]byte(raw), &scheme); err != nil {
			return DefaultMatriculeScheme(), fmt.Errorf("décodage numérotation des matricules: %w", err)
		}
		scheme = scheme.Normalize()
		if scheme.Validate() != nil {
			scheme = DefaultMatriculeScheme()
		}
	}
	// The local installation code wins over a code saved inside the scheme
	// by an earlier version (then still used as is).
	var code string
	err = db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, matriculeInstallationKey).Scan(&code)
	switch {
	case err == nil:
		var value string
		if json.Unmarshal([]byte(code), &value) == nil {
			if normalized, err := NormalizeInstallationCode(value); err == nil {
				scheme.InstallationCode = normalized
			}
		}
	case !errors.Is(err, sql.ErrNoRows):
		return scheme, fmt.Errorf("lecture du code d'installation: %w", err)
	}
	return scheme, nil
}

// SaveMatriculeScheme validates and stores the scheme and this
// installation's code.
func (store *Store) SaveMatriculeScheme(ctx context.Context, scheme MatriculeScheme) (MatriculeScheme, error) {
	scheme = scheme.Normalize()
	if err := scheme.Validate(); err != nil {
		return MatriculeScheme{}, err
	}
	if err := store.SaveSharedMatriculeScheme(ctx, scheme); err != nil {
		return MatriculeScheme{}, err
	}
	if err := store.SaveInstallationCode(ctx, scheme.InstallationCode); err != nil {
		return MatriculeScheme{}, err
	}
	return store.GetMatriculeScheme(ctx)
}

// SaveSharedMatriculeScheme stores the group-wide part of the scheme (the
// installation code is left out and kept as is): local save of the main
// site, or matricule_scheme.save received from it.
func (store *Store) SaveSharedMatriculeScheme(ctx context.Context, scheme MatriculeScheme) error {
	scheme = scheme.Normalize()
	scheme.InstallationCode = ""
	if err := scheme.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(scheme)
	if err != nil {
		return err
	}
	if _, err := store.q().ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, matriculeSchemeKey, string(raw)); err != nil {
		return fmt.Errorf("enregistrement numérotation des matricules: %w", err)
	}
	return nil
}

// SaveInstallationCode stores this installation's code (local).
func (store *Store) SaveInstallationCode(ctx context.Context, code string) error {
	code, err := NormalizeInstallationCode(code)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(code)
	if _, err := store.q().ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, matriculeInstallationKey, string(raw)); err != nil {
		return fmt.Errorf("enregistrement du code d'installation: %w", err)
	}
	return nil
}

// SharedScheme returns the group-wide part of a scheme (what the main site
// relays).
func (scheme MatriculeScheme) SharedScheme() MatriculeScheme {
	scheme = scheme.Normalize()
	scheme.InstallationCode = ""
	return scheme
}

// SameShared reports whether two schemes have the same group-wide part.
func (scheme MatriculeScheme) SameShared(other MatriculeScheme) bool {
	a, _ := json.Marshal(scheme.SharedScheme())
	b, _ := json.Marshal(other.SharedScheme())
	return string(a) == string(b)
}

// SetInstallationGuard installs the check run before a matricule is numbered
// automatically (CreateEmployee, CSV import): the app refuses an empty
// installation code while relay sync is on, or a code claimed by another
// installation of the group.
func (store *Store) SetInstallationGuard(guard func(ctx context.Context, code string) error) {
	store.installationGuard = guard
}

func (store *Store) checkInstallation(ctx context.Context, scheme MatriculeScheme) error {
	if store.installationGuard == nil {
		return nil
	}
	return store.installationGuard(ctx, scheme.InstallationCode)
}

type matriculeQueryer interface {
	matriculeRowQuerier
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// highestNumber returns the largest N among matricules "<prefix>N" (digits only).
func highestNumber(ctx context.Context, db matriculeQueryer, prefix string) (int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT substr(id, ?) FROM employees WHERE left(id, ?) = ?`, len(prefix)+1, len(prefix), prefix)
	if err != nil {
		return 0, fmt.Errorf("lecture des matricules: %w", err)
	}
	defer rows.Close()
	var highest int64
	for rows.Next() {
		var rest string
		if err := rows.Scan(&rest); err != nil {
			return 0, err
		}
		if rest == "" || strings.Trim(rest, "0123456789") != "" || len(rest) > 12 {
			continue
		}
		if n, err := strconv.ParseInt(rest, 10, 64); err == nil && n > highest {
			highest = n
		}
	}
	return highest, rows.Err()
}

func matriculeTaken(ctx context.Context, db matriculeRowQuerier, id string) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM employees WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("contrôle du matricule: %w", err)
	}
	return true, nil
}

// firstFree renders numbers from n until one is not used yet.
func firstFree(ctx context.Context, db matriculeRowQuerier, scheme MatriculeScheme, prefix string, n int64) (string, int64, error) {
	for attempt := 0; attempt < 100_000; attempt++ {
		id, err := scheme.Render(prefix, n)
		if err != nil {
			return "", 0, err
		}
		taken, err := matriculeTaken(ctx, db, id)
		if err != nil {
			return "", 0, err
		}
		if !taken {
			return id, n, nil
		}
		n++
	}
	return "", 0, errors.New("id: aucun matricule libre trouvé")
}

// nextNumber is where a namespace continues: its counter, at least Start, and
// after the highest matricule already present (seeders, imports, sync, manual
// entries) when the counter is new.
func nextNumber(ctx context.Context, db matriculeQueryer, scheme MatriculeScheme, prefix string, counter int64, fresh bool) (int64, error) {
	next := counter
	if next < scheme.Start {
		next = scheme.Start
	}
	if fresh {
		highest, err := highestNumber(ctx, db, prefix)
		if err != nil {
			return 0, err
		}
		if highest >= next {
			next = highest + 1
		}
	}
	return next, nil
}

// allocateMatricule reserves the next free matricule of the employee's
// namespace inside tx. The counter row is locked (SELECT … FOR UPDATE) until
// tx ends, so concurrent creations — other users, other connections — wait
// and get the following number. Existing matricules are skipped.
func allocateMatricule(ctx context.Context, tx *Tx, scheme MatriculeScheme, siteID, hireDate string, now time.Time) (string, error) {
	prefix := scheme.RenderPrefix(siteID, hireDate, now)
	key := matriculeCounterPrefix + prefix
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, '0') ON CONFLICT(key) DO NOTHING`, key); err != nil {
		return "", fmt.Errorf("compteur de matricules: %w", err)
	}
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ? FOR UPDATE`, key).Scan(&raw); err != nil {
		return "", fmt.Errorf("compteur de matricules: %w", err)
	}
	counter, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	next, err := nextNumber(ctx, tx, scheme, prefix, counter, counter == 0)
	if err != nil {
		return "", err
	}
	id, used, err := firstFree(ctx, tx, scheme, prefix, next)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE app_settings SET value_json = ?, updated_at = paie_now() WHERE key = ?`, strconv.FormatInt(used+1, 10), key); err != nil {
		return "", fmt.Errorf("compteur de matricules: %w", err)
	}
	return id, nil
}

// PeekMatricule returns the matricule a new employee of siteID would get now,
// without reserving it (the number is taken at save time).
func (store *Store) PeekMatricule(ctx context.Context, siteID, hireDate string) (MatriculePreview, error) {
	scheme, err := store.GetMatriculeScheme(ctx)
	if err != nil {
		return MatriculePreview{}, err
	}
	preview := MatriculePreview{Mode: scheme.Mode, Editable: scheme.Mode == MatriculeManual || scheme.AllowEdit}
	if scheme.Mode != MatriculeAuto {
		return preview, nil
	}
	prefix := scheme.RenderPrefix(siteID, hireDate, time.Now())
	var raw string
	err = store.q().QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, matriculeCounterPrefix+prefix).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return MatriculePreview{}, fmt.Errorf("compteur de matricules: %w", err)
	}
	counter, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	next, err := nextNumber(ctx, store.q(), scheme, prefix, counter, counter == 0)
	if err != nil {
		return MatriculePreview{}, err
	}
	preview.Value, _, err = firstFree(ctx, store.q(), scheme, prefix, next)
	return preview, err
}

// ErrMatriculeTaken is returned when a typed matricule already exists.
type ErrMatriculeTaken struct{ ID string }

func (err *ErrMatriculeTaken) Error() string {
	return fmt.Sprintf("id: le matricule %s est déjà attribué à un autre salarié", err.ID)
}

// insertEmployeeSQL creates a row and never touches an existing one.
var insertEmployeeSQL = upsertSQL[:strings.Index(upsertSQL, "ON CONFLICT")] + "ON CONFLICT(id) DO NOTHING"

// CreateEmployee adds a new employee. An empty ID (or any ID when the scheme
// is automatic and not editable) is numbered by the scheme inside the insert
// transaction; a typed ID that already exists is refused — a creation never
// overwrites another person's record.
func (store *Store) CreateEmployee(ctx context.Context, employee payroll.Employee) (payroll.Employee, error) {
	scheme, err := store.GetMatriculeScheme(ctx)
	if err != nil {
		return payroll.Employee{}, err
	}
	employee.ID = strings.TrimSpace(employee.ID)
	if scheme.Mode == MatriculeAuto && !scheme.AllowEdit {
		employee.ID = ""
	}
	if employee.ID == "" && scheme.Mode != MatriculeAuto {
		return payroll.Employee{}, errors.New("id: saisissez le matricule (numérotation manuelle)")
	}
	if employee.ID == "" {
		if err := store.checkInstallation(ctx, scheme); err != nil {
			return payroll.Employee{}, err
		}
	}
	// A new person gets a new identity, whatever the caller sent.
	employee.PersonUID = newPersonUID()
	check := employee
	if check.ID == "" {
		check.ID = "AUTO"
	}
	if issues := payroll.Validate(check); len(issues) > 0 {
		return payroll.Employee{}, fmt.Errorf("%s: %s", issues[0].Field, issues[0].Message)
	}
	// Gross computed with the prime d'ancienneté choice the profile will hold.
	if employee, err = withResolvedSeniority(ctx, store.q(), employee); err != nil {
		return payroll.Employee{}, err
	}
	employee = withComputedGross(employee)
	var created payroll.Employee
	for attempt := 0; attempt < 5; attempt++ {
		created, err = store.createEmployeeOnce(ctx, employee, scheme)
		if err == nil || !retryableLockError(err) {
			break
		}
		time.Sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
	}
	return created, err
}

func (store *Store) createEmployeeOnce(ctx context.Context, employee payroll.Employee, scheme MatriculeScheme) (payroll.Employee, error) {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return payroll.Employee{}, fmt.Errorf("création salarié: %w", err)
	}
	defer tx.Rollback()
	auto := employee.ID == ""
	for attempt := 0; ; attempt++ {
		if auto {
			if employee.ID, err = allocateMatricule(ctx, tx, scheme, employee.SiteID, employee.HireDate, time.Now()); err != nil {
				return payroll.Employee{}, err
			}
		}
		if attempt == 0 {
			if err := checkUniqueIdentifiers(ctx, tx, employee); err != nil {
				return payroll.Employee{}, err
			}
		}
		result, err := tx.ExecContext(ctx, insertEmployeeSQL, employeeArgs(employee)...)
		if err != nil {
			return payroll.Employee{}, fmt.Errorf("création salarié: %w", err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return payroll.Employee{}, fmt.Errorf("création salarié: %w", err)
		} else if affected == 1 {
			break
		}
		// The ID was inserted meanwhile by a writer that does not use the
		// counter (manual entry, import, sync): auto takes the next number.
		if !auto || attempt >= 20 {
			return payroll.Employee{}, matriculeTakenError(ctx, tx, employee.ID)
		}
	}
	if _, err := tx.ExecContext(ctx, profileOverwriteSQL, encodeProfileJSON(employee), employee.ID); err != nil {
		return payroll.Employee{}, fmt.Errorf("enregistrement fiche salarié: %w", err)
	}
	if _, err := reconcileSeniority(ctx, tx, employee.ID); err != nil {
		return payroll.Employee{}, err
	}
	if err := journalEmployeeSave(ctx, tx, payroll.Employee{}, false, employee.ID); err != nil {
		return payroll.Employee{}, err
	}
	if err := tx.Commit(); err != nil {
		return payroll.Employee{}, fmt.Errorf("création salarié: %w", err)
	}
	return employee, nil
}

func matriculeTakenError(_ context.Context, _ *Tx, id string) error {
	// The owner is not named: the record may belong to a site the user cannot see.
	return &ErrMatriculeTaken{ID: id}
}

// importNumbering assigns matricules to CSV rows without one.
type importNumbering struct {
	scheme MatriculeScheme
	now    time.Time
	// guard: why automatic numbering is refused (see SetInstallationGuard).
	guard error
	// sites: folded site code or name → site ID (CSV « Site » column).
	sites map[string]string
	// scope: the sites this poste manages (nil: all).
	scope []string
}

// foldSiteKey compares site codes and names case-, accent- and
// space-insensitively.
func foldSiteKey(value string) string {
	value = csvHeaderAccents.Replace(strings.ToLower(strings.TrimSpace(value)))
	return strings.Join(strings.Fields(value), " ")
}

// resolveSite maps the CSV « Site » value (code or name) to a site ID. An
// empty value keeps the default (new fiche: main site; update: unchanged);
// an unknown site refuses the row.
func (numbering *importNumbering) resolveSite(employee *payroll.Employee) error {
	raw := strings.TrimSpace(employee.SiteID)
	if raw == "" {
		return nil
	}
	id, ok := numbering.sites[foldSiteKey(raw)]
	if !ok {
		return fmt.Errorf("site: « %s » inconnu (indiquez le code ou le nom d'un site de Paramètres › Sites)", raw)
	}
	employee.SiteID = id
	return nil
}

func (store *Store) newImportNumbering(ctx context.Context) (*importNumbering, error) {
	scheme, err := store.GetMatriculeScheme(ctx)
	if err != nil {
		return nil, err
	}
	numbering := &importNumbering{scheme: scheme, now: time.Now(), sites: map[string]string{}}
	numbering.scope, _ = ctx.Value(importSitesKey{}).([]string)
	sites, err := store.ListSites(ctx)
	if err != nil {
		return nil, err
	}
	// Codes first: a site name never shadows another site's code.
	for _, site := range sites {
		if key := foldSiteKey(site.Name); key != "" {
			numbering.sites[key] = site.ID
		}
	}
	for _, site := range sites {
		numbering.sites[foldSiteKey(site.ID)] = site.ID
	}
	if scheme.Mode == MatriculeAuto {
		numbering.guard = store.checkInstallation(ctx, scheme)
	}
	return numbering, nil
}

// importPending is a CSV row left without a matricule: numbered once the
// whole file is read, in hire-date order (see importNumbering.drain).
type importPending struct {
	employee payroll.Employee
	line     int
	warnings []string
}

// identify keeps the matricule present in the file, or finds the same person
// already registered (re-import of a file without matricules: update that
// record instead of numbering a duplicate). It reports whether the row now
// has a matricule, and refuses a row for a site this poste does not manage
// or one that would move a registered employee to another site.
func (numbering *importNumbering) identify(ctx context.Context, tx *Tx, employee *payroll.Employee) (bool, error) {
	known, err := numbering.findIdentity(ctx, tx, employee)
	if err != nil {
		return known, err
	}
	return known, numbering.checkSite(ctx, tx, employee, known)
}

// importSitesKey carries the sites this poste manages (WithImportSites).
type importSitesKey struct{}

// WithImportSites limits an import to the sites this poste manages (nil:
// every site).
func WithImportSites(ctx context.Context, sites []string) context.Context {
	return context.WithValue(ctx, importSitesKey{}, sites)
}

// checkSite: an import never moves a registered employee to another site
// (« Changer de site » does, with its history and sync), and never writes
// for a site this poste does not manage.
func (numbering *importNumbering) checkSite(ctx context.Context, tx *Tx, employee *payroll.Employee, known bool) error {
	existing := ""
	if known {
		err := tx.QueryRowContext(ctx, `SELECT site_id FROM employees WHERE id = ?`, employee.ID).Scan(&existing)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("contrôle du site: %w", err)
		}
	}
	site := strings.TrimSpace(employee.SiteID)
	if existing != "" && site != "" && !strings.EqualFold(site, existing) {
		return fmt.Errorf("site: %s est rattaché au site %s ; l'import ne change pas un salarié de site, utilisez « Changer de site » sur sa fiche", employee.ID, existing)
	}
	if site == "" {
		site = existing
	}
	if site == "" {
		site = "SITE-01"
	}
	if numbering.scope == nil {
		return nil
	}
	for _, managed := range numbering.scope {
		if strings.EqualFold(strings.TrimSpace(managed), site) {
			return nil
		}
	}
	return fmt.Errorf("site: %s n'est pas géré par ce poste (sites de ce poste : %s)", site, strings.Join(numbering.scope, ", "))
}

func (numbering *importNumbering) findIdentity(ctx context.Context, tx *Tx, employee *payroll.Employee) (bool, error) {
	if employee.ID != "" {
		return true, nil
	}
	cin := strings.ToUpper(strings.ReplaceAll(employee.CIN, " ", ""))
	lookups := []struct{ query, value string }{
		{`SELECT id FROM employees WHERE cin = ? ORDER BY id LIMIT 1`, cin},
	}
	if employee.ForeignDocument() {
		lookups = append(lookups, struct{ query, value string }{
			`SELECT id FROM employees WHERE paie_profile(profile_json)->>'idDocNumber' = ? ORDER BY id LIMIT 1`,
			strings.ToUpper(mavalid.Compact(employee.IDDocNumber)),
		})
	}
	for _, lookup := range lookups {
		if lookup.value == "" {
			continue
		}
		var existing string
		err := tx.QueryRowContext(ctx, lookup.query, lookup.value).Scan(&existing)
		if err == nil {
			employee.ID = existing
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("contrôle de l'identité: %w", err)
		}
	}
	return false, nil
}

// assign gives employee a matricule when the CSV left it empty. A matricule
// present in the file is kept (re-imports update the same people).
func (numbering *importNumbering) assign(ctx context.Context, tx *Tx, employee *payroll.Employee) error {
	if known, err := numbering.findIdentity(ctx, tx, employee); err != nil || known {
		if err == nil {
			err = numbering.checkSite(ctx, tx, employee, true)
		}
		return err
	}
	if numbering.scheme.Mode != MatriculeAuto {
		return errors.New("matricule: obligatoire (numérotation manuelle dans Paramètres)")
	}
	if numbering.guard != nil {
		return numbering.guard
	}
	id, err := allocateMatricule(ctx, tx, numbering.scheme, employee.SiteID, employee.HireDate, numbering.now)
	if err != nil {
		return err
	}
	employee.ID = id
	return nil
}

// sortImportPending orders the rows to number by seniority: hire date (oldest
// first, unknown last), then last name, first name, and file line.
func sortImportPending(rows []importPending) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].employee, rows[j].employee
		ah, bh := strings.TrimSpace(a.HireDate), strings.TrimSpace(b.HireDate)
		if (ah == "") != (bh == "") {
			return bh == ""
		}
		if ah != bh {
			return ah < bh
		}
		if c := compareFold(a.LastName, b.LastName); c != 0 {
			return c < 0
		}
		if c := compareFold(a.FirstName, b.FirstName); c != 0 {
			return c < 0
		}
		return rows[i].line < rows[j].line
	})
}

func compareFold(a, b string) int {
	return strings.Compare(strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b)))
}
