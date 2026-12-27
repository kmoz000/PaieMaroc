package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Missing or invalid data (notifications centre). Two severities:
//   - NoticeBlocking: the payroll calculation or an export/declaration would
//     fail or be wrong (payroll.Validate errors, identifier with a bad key,
//     company identifiers the declarations need);
//   - NoticeTodo: should be completed (CNSS number of a new entrant, dates,
//     contract, site details), the payroll still runs.
//
// The rules reuse internal/mavalid and payroll.Validate (never tightened):
// empty values are only reported here, never refused at save.
const (
	NoticeBlocking = "blocking"
	NoticeTodo     = "todo"

	noticeMaxPage = 100
)

// DataNoticeField is one missing or invalid field of a record.
type DataNoticeField struct {
	Field    string `json:"field"`
	Label    string `json:"label"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

// DataNotice groups the problems of one record (company, site, employee,
// period). Severity is the worst of its fields.
type DataNotice struct {
	ID       string            `json:"id"`
	Scope    string            `json:"scope"` // company | site | employee | period
	EntityID string            `json:"entityId"`
	SiteID   string            `json:"siteId"`
	Label    string            `json:"label"`
	Severity string            `json:"severity"`
	Fields   []DataNoticeField `json:"fields"`
}

// DataNoticeSite counts the notices of one site (records with a problem).
type DataNoticeSite struct {
	SiteID   string `json:"siteId"`
	Name     string `json:"name"`
	Blocking int    `json:"blocking"`
	Todo     int    `json:"todo"`
}

// DataNotices is one page of the notifications centre. Blocking and Todo
// count every record in scope (all pages); General (company, sites, periods)
// is always complete; Employees is a keyset page.
type DataNotices struct {
	Blocking   int              `json:"blocking"`
	Todo       int              `json:"todo"`
	Sites      []DataNoticeSite `json:"sites"`
	General    []DataNotice     `json:"general"`
	Employees  []DataNotice     `json:"employees"`
	NextCursor string           `json:"nextCursor"`
	// EmployeeMatches: employees with a problem matching the filters.
	EmployeeMatches int `json:"employeeMatches"`
}

// DataNoticeQuery selects what the caller may see and which page.
type DataNoticeQuery struct {
	// Sites limits the employees and sites (nil = every site).
	Sites []string
	// Company, Employees, Periods: sections the user's rights allow.
	Company   bool
	Employees bool
	Periods   bool
	// SiteID filters the employee page ("" = every allowed site).
	SiteID string
	// BlockingOnly keeps only blocking items in the pages (counts unchanged).
	BlockingOnly bool
	Cursor       string
	Limit        int
}

type noticeBuilder struct {
	notice DataNotice
}

func newNotice(scope, entity, site, label string) *noticeBuilder {
	return &noticeBuilder{notice: DataNotice{ID: scope + ":" + entity, Scope: scope, EntityID: entity, SiteID: site, Label: label, Fields: []DataNoticeField{}}}
}

func (builder *noticeBuilder) add(severity, field, label, message string) {
	builder.notice.Fields = append(builder.notice.Fields, DataNoticeField{Field: field, Label: label, Message: message, Severity: severity})
	if severity == NoticeBlocking || builder.notice.Severity == "" {
		builder.notice.Severity = severity
	}
}

func (builder *noticeBuilder) result() (DataNotice, bool) {
	return builder.notice, len(builder.notice.Fields) > 0
}

// DataNotices computes the notifications centre. Cost: the small tables are
// read whole; employees are streamed once (only the needed columns) to count,
// and only the requested page is returned.
func (store *Store) DataNotices(ctx context.Context, query DataNoticeQuery) (DataNotices, error) {
	result := DataNotices{Sites: []DataNoticeSite{}, General: []DataNotice{}, Employees: []DataNotice{}}
	if query.Limit <= 0 || query.Limit > noticeMaxPage {
		query.Limit = 50
	}
	allowed := func(site string) bool {
		if query.Sites == nil {
			return true
		}
		for _, id := range query.Sites {
			if strings.EqualFold(id, site) {
				return true
			}
		}
		return false
	}
	sites, err := store.ListSites(ctx)
	if err != nil {
		return result, err
	}
	siteIndex := map[string]int{}
	for _, site := range sites {
		if !allowed(site.ID) {
			continue
		}
		siteIndex[site.ID] = len(result.Sites)
		result.Sites = append(result.Sites, DataNoticeSite{SiteID: site.ID, Name: site.Name})
	}
	count := func(notice DataNotice) {
		if notice.Severity == NoticeBlocking {
			result.Blocking++
		} else {
			result.Todo++
		}
		if index, ok := siteIndex[notice.SiteID]; ok {
			if notice.Severity == NoticeBlocking {
				result.Sites[index].Blocking++
			} else {
				result.Sites[index].Todo++
			}
		}
	}
	general := func(notice DataNotice, ok bool) {
		if !ok {
			return
		}
		count(notice)
		if !query.BlockingOnly || notice.Severity == NoticeBlocking {
			result.General = append(result.General, notice)
		}
	}

	company, err := store.GetCompanySettings(ctx)
	if err != nil {
		return result, err
	}
	if query.Company {
		general(companyNotice(company))
		for _, site := range sites {
			if allowed(site.ID) && site.Enabled {
				general(siteNotice(site))
			}
		}
	}
	if query.Periods && query.Sites == nil {
		notices, err := store.periodNotices(ctx)
		if err != nil {
			return result, err
		}
		for _, notice := range notices {
			general(notice, true)
		}
	}
	// Relay identity conflicts: a matricule conflict is shown to the users of
	// the local employee's site; an installation-code conflict (no site) to
	// unrestricted users only.
	if query.Company || query.Employees {
		conflicts, err := store.OpenSyncConflicts(ctx)
		if err != nil {
			return result, err
		}
		for _, conflict := range conflicts {
			if conflict.SiteID == "" && query.Sites != nil {
				continue
			}
			if conflict.SiteID != "" && !allowed(conflict.SiteID) {
				continue
			}
			general(syncConflictNotice(conflict), true)
		}
	}
	if query.Employees {
		if err := store.employeeNotices(ctx, query, allowed, count, &result); err != nil {
			return result, err
		}
	}
	return result, nil
}

func companyNotice(company CompanySettings) (DataNotice, bool) {
	builder := newNotice("company", "company", "", "Entreprise")
	required := []struct {
		field, label, value string
		severity            string
		check               func(string) (string, error)
	}{
		{"name", "Raison sociale", company.Name, NoticeBlocking, nil},
		{"ice", "ICE", company.ICE, NoticeBlocking, mavalid.ICE},
		{"if", "Identifiant fiscal (IF)", company.IF, NoticeBlocking, mavalid.IF},
		{"affiliateCnss", "N° d'affiliation CNSS", company.AffiliateCNSS, NoticeBlocking, mavalid.CNSSAffiliate},
		{"rib", "RIB de l'entreprise", company.RIB, NoticeBlocking, mavalid.RIB},
		{"rc", "Registre de commerce (RC)", company.RC, NoticeTodo, mavalid.RC},
		{"patente", "Taxe professionnelle", company.Patente, NoticeTodo, mavalid.TaxePro},
		{"address", "Adresse", company.Address, NoticeTodo, nil},
		{"city", "Ville", company.City, NoticeTodo, nil},
	}
	for _, item := range required {
		if strings.TrimSpace(item.value) == "" {
			builder.add(item.severity, item.field, item.label, item.label+" manquant(e).")
			continue
		}
		if item.check != nil {
			if _, err := item.check(item.value); err != nil {
				builder.add(NoticeBlocking, item.field, item.label, err.Error())
			}
		}
	}
	return builder.result()
}

func siteNotice(site Site) (DataNotice, bool) {
	builder := newNotice("site", site.ID, site.ID, site.Name+" ("+site.ID+")")
	if value := strings.TrimSpace(site.CNSSAffiliate); value == "" {
		builder.add(NoticeTodo, "cnssAffiliate", "N° d'affiliation CNSS du site", "N° d'affiliation CNSS du site non renseigné.")
	} else if _, err := mavalid.CNSSAffiliate(value); err != nil {
		builder.add(NoticeBlocking, "cnssAffiliate", "N° d'affiliation CNSS du site", err.Error())
	}
	if value := strings.TrimSpace(site.RIB); value == "" {
		builder.add(NoticeTodo, "rib", "RIB du site", "RIB du site non renseigné.")
	} else if _, err := mavalid.RIB(value); err != nil {
		builder.add(NoticeBlocking, "rib", "RIB du site", err.Error())
	}
	return builder.result()
}

// employeeNoticeFor applies the rules to one employee (master record).
func employeeNoticeFor(employee payroll.Employee) (DataNotice, bool) {
	name := strings.TrimSpace(employee.FirstName + " " + employee.LastName)
	if name == "" {
		name = employee.ID
	}
	site := strings.TrimSpace(employee.SiteID)
	if site == "" {
		site = "SITE-01"
	}
	builder := newNotice("employee", employee.ID, site, name+" ("+employee.ID+")")
	seen := map[string]bool{}
	// Blocking: what the calculation refuses (lenient on purpose) plus the
	// identifier keys checked at save.
	for _, issue := range payroll.Validate(employee) {
		if !seen[issue.Field] {
			seen[issue.Field] = true
			builder.add(NoticeBlocking, issue.Field, employeeFieldLabel(issue.Field), issue.Message)
		}
	}
	if !seen["rib"] && payroll.HasInvalidRIBKey(employee.RIB) {
		seen["rib"] = true
		builder.add(NoticeBlocking, "rib", employeeFieldLabel("rib"), mavalid.MsgRIBKey)
	}
	if !seen["rib"] && strings.TrimSpace(employee.RIB) == "" && employee.PaidByTransfer() {
		seen["rib"] = true
		builder.add(NoticeTodo, "rib", employeeFieldLabel("rib"), "RIB manquant : virement impossible. Saisissez le RIB, ou choisissez Espèces / Chèque comme mode de règlement.")
	}
	// To complete: the payroll runs, but declarations and documents need them.
	todo := []struct{ field, value, message string }{
		{"cnss", employee.CNSS, "N° CNSS vide : le salarié est déclaré comme nouvel entrant."},
		{"hireDate", employee.HireDate, "Date d'embauche manquante (ancienneté, congés, documents)."},
		{"birthDate", employee.BirthDate, "Date de naissance manquante."},
		// contractType is not checked: the form shows CDI for an empty value.
		{"jobTitle", employee.JobTitle, "Fonction manquante."},
		{"address", employee.Address, "Adresse manquante (état annuel, documents)."},
	}
	for _, item := range todo {
		if !seen[item.field] && strings.TrimSpace(item.value) == "" {
			builder.add(NoticeTodo, item.field, employeeFieldLabel(item.field), item.message)
		}
	}
	// Foreign worker: the passport or carte de séjour replaces the CIN.
	if !employee.IsMoroccan() && strings.TrimSpace(employee.CIN) == "" && strings.TrimSpace(employee.IDDocNumber) == "" {
		builder.add(NoticeTodo, "idDocNumber", employeeFieldLabel("idDocNumber"), "Salarié étranger sans pièce d'identité : saisissez le passeport ou la carte de séjour.")
	}
	if expiry, err := time.Parse("2006-01-02", strings.TrimSpace(employee.IDDocExpiry)); err == nil && employee.ExitDate == "" &&
		expiry.Before(time.Now().Truncate(24*time.Hour)) {
		builder.add(NoticeTodo, "idDocExpiry", employeeFieldLabel("idDocExpiry"),
			"Pièce d'identité expirée le "+expiry.Format("02/01/2006")+" : demandez le renouvellement.")
	}
	// Prime d'ancienneté set aside while the service gives a legal rate.
	if employee.ExitDate == "" && payroll.SeniorityWaivedWarns(employee, time.Now().UTC().Truncate(24*time.Hour)) {
		builder.add(NoticeTodo, "seniorityMode", employeeFieldLabel("seniorityMode"), payroll.SeniorityWaivedMessage)
	}
	return builder.result()
}

func employeeFieldLabel(field string) string {
	switch field {
	case "firstName":
		return "Prénom"
	case "lastName":
		return "Nom"
	case "cin":
		return "CIN"
	case "cnss":
		return "N° CNSS"
	case "rib":
		return "RIB"
	case "grossCentimes":
		return "Salaire brut"
	case "exemptCentimes":
		return "Éléments exonérés"
	case "daysWorked":
		return "Jours travaillés"
	case "dependants":
		return "Personnes à charge"
	case "hireDate":
		return "Date d'embauche"
	case "birthDate":
		return "Date de naissance"
	case "contractType":
		return "Type de contrat"
	case "jobTitle":
		return "Fonction"
	case "address":
		return "Adresse"
	case "advanceCentimes":
		return "Avance"
	case "id":
		return "Matricule"
	case "idDocNumber":
		return "Pièce d'identité"
	case "idDocExpiry":
		return "Expiration de la pièce"
	case "exitDate":
		return "Date de sortie"
	case "seniorityMode":
		return "Prime d'ancienneté"
	case "dailyRateCentimes":
		return "Taux journalier"
	}
	return field
}

func (store *Store) employeeNotices(ctx context.Context, query DataNoticeQuery, allowed func(string) bool,
	count func(DataNotice), result *DataNotices) error {
	rows, err := store.q().QueryContext(ctx, `SELECT id, first_name, last_name, cin, cnss, rib, days_worked, dependants,
		gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title, site_id, profile_json
		FROM employees ORDER BY id`)
	if err != nil {
		return fmt.Errorf("contrôle des salariés: %w", err)
	}
	defer rows.Close()
	siteFilter := strings.TrimSpace(query.SiteID)
	for rows.Next() {
		var employee payroll.Employee
		var profileJSON string
		if err := rows.Scan(&employee.ID, &employee.FirstName, &employee.LastName, &employee.CIN, &employee.CNSS,
			&employee.RIB, &employee.DaysWorked, &employee.Dependants, &employee.GrossCentimes, &employee.ExemptCentimes,
			&employee.AdvanceCentimes, &employee.HireDate, &employee.JobTitle, &employee.SiteID, &profileJSON); err != nil {
			return fmt.Errorf("contrôle des salariés: %w", err)
		}
		site := strings.TrimSpace(employee.SiteID)
		if site == "" {
			site = "SITE-01"
		}
		if !allowed(site) {
			continue
		}
		applyNoticeProfile(&employee, profileJSON)
		notice, ok := employeeNoticeFor(employee)
		if !ok {
			continue
		}
		count(notice)
		if siteFilter != "" && !strings.EqualFold(site, siteFilter) {
			continue
		}
		if query.BlockingOnly && notice.Severity != NoticeBlocking {
			continue
		}
		result.EmployeeMatches++
		if employee.ID <= query.Cursor {
			continue
		}
		if len(result.Employees) < query.Limit {
			result.Employees = append(result.Employees, notice)
		} else if result.NextCursor == "" {
			result.NextCursor = result.Employees[len(result.Employees)-1].EntityID
		}
	}
	return rows.Err()
}

// applyNoticeProfile reads only what the rules need from profile_json (a
// damaged profile is not an error here: the fields simply read as empty).
func applyNoticeProfile(employee *payroll.Employee, raw string) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return
	}
	var profile struct {
		ContractType       string `json:"contractType"`
		BirthDate          string `json:"birthDate"`
		Address            string `json:"address"`
		BaseSalaryCentimes int64  `json:"baseSalaryCentimes"`
		TargetNetCentimes  int64  `json:"targetNetCentimes"`
		HourlyPaid         bool   `json:"hourlyPaid"`
		HourlyRate         int64  `json:"hourlyRateCentimes"`
		DailyPaid          bool   `json:"dailyPaid"`
		DailyRate          int64  `json:"dailyRateCentimes"`
		SeniorityMode      string `json:"seniorityMode"`
		SeniorityOff       bool   `json:"seniorityOff"`
		Nationality        string `json:"nationality"`
		IDDocType          string `json:"idDocType"`
		IDDocNumber        string `json:"idDocNumber"`
		IDDocExpiry        string `json:"idDocExpiry"`
		ExitDate           string `json:"exitDate"`
	}
	if json.Unmarshal([]byte(raw), &profile) != nil {
		return
	}
	employee.ContractType, employee.BirthDate, employee.Address = profile.ContractType, profile.BirthDate, profile.Address
	employee.BaseSalaryCentimes, employee.TargetNetCentimes = profile.BaseSalaryCentimes, profile.TargetNetCentimes
	employee.HourlyPaid, employee.HourlyRateCentimes = profile.HourlyPaid, profile.HourlyRate
	employee.DailyPaid, employee.DailyRateCentimes = profile.DailyPaid, profile.DailyRate
	employee.SeniorityMode, employee.SeniorityOff = profile.SeniorityMode, profile.SeniorityOff
	employee.Nationality, employee.IDDocType, employee.IDDocNumber = profile.Nationality, profile.IDDocType, profile.IDDocNumber
	employee.IDDocExpiry, employee.ExitDate = profile.IDDocExpiry, profile.ExitDate
}

// periodNotices checks the draft months: an empty month (cannot be closed),
// employees with no day entered, and attendance devices without any punch
// in the month (attendance not imported).
func (store *Store) periodNotices(ctx context.Context) ([]DataNotice, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT p.period,
		(SELECT count(*) FROM payroll_entries e WHERE e.period = p.period),
		(SELECT count(*) FROM payroll_entries e WHERE e.period = p.period AND e.days_worked = 0),
		(SELECT count(*) FROM payroll_entries e JOIN employees m ON m.id = e.employee_id
			WHERE e.period = p.period AND paie_exit_month(m.profile_json) = p.period)
		FROM payroll_periods p WHERE p.status = 'draft' ORDER BY p.period DESC`)
	if err != nil {
		return nil, fmt.Errorf("contrôle des périodes: %w", err)
	}
	type draft struct {
		period                string
		entries, noDay, exits int
	}
	var drafts []draft
	for rows.Next() {
		var item draft
		if err := rows.Scan(&item.period, &item.entries, &item.noDay, &item.exits); err != nil {
			rows.Close()
			return nil, err
		}
		drafts = append(drafts, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var devices int
	if err := store.q().QueryRowContext(ctx, `SELECT count(*) FROM attendance_devices`).Scan(&devices); err != nil {
		return nil, fmt.Errorf("contrôle du pointage: %w", err)
	}
	notices := []DataNotice{}
	for _, item := range drafts {
		builder := newNotice("period", item.period, "", "Paie "+item.period)
		if item.entries == 0 {
			builder.add(NoticeBlocking, "roster", "Salariés du mois", "Aucun salarié dans la paie : elle ne peut pas être clôturée.")
		} else if item.noDay > 0 {
			builder.add(NoticeTodo, "daysWorked", "Jours travaillés",
				fmt.Sprintf("%d salarié(s) sans jour travaillé saisi : variables du mois à compléter.", item.noDay))
		}
		// Fail closed: a year without a confirmed rules file is computed with
		// the latest rules and flagged here (warn, never block).
		if _, warning := payroll.RulesFor(item.period); warning != "" {
			builder.add(NoticeTodo, "rules", "Barème", warning+".")
		}
		if item.exits > 0 {
			builder.add(NoticeTodo, "exits", "Sorties du mois",
				fmt.Sprintf("%d salarié(s) sortant(s) ce mois : établir le solde de tout compte (Documents RH).", item.exits))
		}
		if devices > 0 {
			if month, err := time.Parse("2006-01", item.period); err == nil {
				var punches bool
				if err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM attendance_punches
					WHERE voided_at = '' AND held_month = '' AND occurred_at >= ? AND occurred_at < ?)`, month.Format("2006-01-02"),
					month.AddDate(0, 1, 0).Format("2006-01-02")).Scan(&punches); err != nil {
					return nil, fmt.Errorf("contrôle du pointage: %w", err)
				}
				if !punches {
					builder.add(NoticeTodo, "attendance", "Pointage", "Aucun pointage importé pour ce mois.")
				}
			}
		}
		if notice, ok := builder.result(); ok {
			notices = append(notices, notice)
		}
	}
	held, err := store.heldPunchNotices(ctx)
	if err != nil {
		return nil, err
	}
	notices = append(notices, held...)
	sort.SliceStable(notices, func(i, j int) bool { return notices[i].EntityID > notices[j].EntityID })
	return notices, nil
}

// heldPunchNotices: one notice per closed month holding clock punches read
// after its close (kept aside, counted when the month is reopened).
func (store *Store) heldPunchNotices(ctx context.Context) ([]DataNotice, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT held_month, count(*) FROM attendance_punches
		WHERE held_month <> '' AND voided_at = '' GROUP BY held_month ORDER BY held_month`)
	if err != nil {
		return nil, fmt.Errorf("pointages en attente: %w", err)
	}
	defer rows.Close()
	var notices []DataNotice
	for rows.Next() {
		var month string
		var count int
		if err := rows.Scan(&month, &count); err != nil {
			return nil, err
		}
		builder := newNotice("period", month, "", "Paie "+month)
		builder.add(NoticeTodo, "attendanceHeld", "Pointage en attente",
			fmt.Sprintf("%d pointage(s) de pointeuse reçu(s) pour le mois clôturé %s : conservés à part, ils seront pris en compte à la réouverture du mois.", count, month))
		if notice, ok := builder.result(); ok {
			notices = append(notices, notice)
		}
	}
	return notices, rows.Err()
}
