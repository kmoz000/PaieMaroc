package hrdocs

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Payslip PDF: the same Sage-style bulletin as the on-screen payslip
// (frontend/src/payslip.tsx — payslipLines there and PayslipLines here are
// pinned by the shared fixture testdata/payslip-lines.json).

// PayslipCumuls are the year-to-date totals printed under the lines.
type PayslipCumuls struct {
	Gross          int64 `json:"gross"`
	NetTaxable     int64 `json:"netTaxable"`
	EmployeeSocial int64 `json:"employeeSocial"`
	CNSSBase       int64 `json:"cnssBase"`
	IncomeTax      int64 `json:"incomeTax"`
	FamilyRelief   int64 `json:"familyRelief"`
	// DaysWorked: days to the half day.
	DaysWorked float64 `json:"daysWorked"`
	NetPay     int64   `json:"netPay"`
}

// Payslip is one bulletin to print.
type Payslip struct {
	Period string         `json:"period"`
	Row    payroll.Result `json:"row"`
	Cumuls *PayslipCumuls `json:"cumuls,omitempty"`
	// Company / Letterhead: the employee's site identity when the site is a
	// separate company (nil = the document's company and letterhead).
	Company    *Company    `json:"company,omitempty"`
	Letterhead *Letterhead `json:"letterhead,omitempty"`
	// Slice: a part-month bulletin (nil = the whole month).
	Slice *PayslipSlice `json:"slice,omitempty"`
}

// PayslipSlice is a part-month bulletin: days StartDay..EndDay of the pay
// month, every amount being the monthly one prorated by Share (the same
// cumulative rule as the part-month bank transfer, exporter.DayShare).
type PayslipSlice struct {
	StartDay int               `json:"startDay"`
	EndDay   int               `json:"endDay"`
	Share    exporter.DayShare `json:"share"`
}

// PayslipCumulsRow is one row of the cumuls table.
type PayslipCumulsRow struct {
	Label  string        `json:"label"`
	Cumuls PayslipCumuls `json:"cumuls"`
	Days   float64       `json:"days"` // days worked, two decimals on a part-month row
}

// PayslipView is what a bulletin prints: the PDF and the on-screen part-month
// preview both read it.
type PayslipView struct {
	From       string             `json:"from"` // 02/01/06
	To         string             `json:"to"`
	MonthLabel string             `json:"monthLabel"`
	Lines      []PayslipLine      `json:"lines"`
	Cumuls     []PayslipCumulsRow `json:"cumuls"`
	NetPay     int64              `json:"netPay"`
	Partial    bool               `json:"partial"`
	Note       string             `json:"note,omitempty"`
}

// ViewOf builds the printed content of a bulletin. The whole month prints the
// lines of the row with the « Période » and « Année » cumuls. A part-month
// bulletin prints every monthly amount prorated to the slice, its own row and
// the whole month (« Mois entier ») instead of the year: the part payment is
// not recorded, so no year-to-date total would be honest.
func ViewOf(slip Payslip) PayslipView {
	row := slip.Row
	period, _ := time.Parse("2006-01", slip.Period)
	last := period.AddDate(0, 1, -1)
	view := PayslipView{
		From: period.Format("02/01/06"), To: last.Format("02/01/06"),
		MonthLabel: frenchMonths[period.Month()-1] + " " + strconv.Itoa(period.Year()),
		Lines:      PayslipLines(row), NetPay: row.NetPay,
	}
	month := PeriodCumuls(row)
	if slip.Slice == nil {
		year := month
		if slip.Cumuls != nil {
			year = *slip.Cumuls
		}
		view.Cumuls = []PayslipCumulsRow{{"Période", month, monthDays(row)}, {"Année", year, year.DaysWorked}}
		return view
	}
	slice := *slip.Slice
	share := slice.Share
	view.Partial = true
	view.From = time.Date(period.Year(), period.Month(), slice.StartDay, 0, 0, 0, 0, time.UTC).Format("02/01/06")
	view.To = time.Date(period.Year(), period.Month(), slice.EndDay, 0, 0, 0, 0, time.UTC).Format("02/01/06")
	for i, line := range view.Lines {
		line.Base, line.Gain, line.Deduction, line.Employer = share.Amount(line.Base), share.Amount(line.Gain), share.Amount(line.Deduction), share.Amount(line.Employer)
		switch {
		case line.Code == "7950":
			line.Number = amountFR(share.Amount(row.ProfessionalExpense))
		case line.Code == "30" && !row.Employee.HourlyPaid:
			// Days are prorated in half days (the unit of days worked), so a
			// slice never prints 15,10 days; slices still add up to the month.
			line.Number = fixed2(sliceDays(share, row))
		case line.Number != "":
			// Hours (two decimals) are prorated in hundredths.
			if v, err := strconv.ParseFloat(strings.Replace(line.Number, ",", ".", 1), 64); err == nil {
				line.Number = fixed2(float64(share.Amount(int64(math.Round(v*100)))) / 100)
			}
		}
		view.Lines[i] = line
	}
	// A small monthly amount can round to zero on a short slice.
	view.Lines = withoutZeroLines(view.Lines)
	part := PayslipCumuls{
		Gross: share.Amount(month.Gross), NetTaxable: share.Amount(month.NetTaxable), EmployeeSocial: share.Amount(month.EmployeeSocial),
		CNSSBase: share.Amount(month.CNSSBase), IncomeTax: share.Amount(month.IncomeTax), FamilyRelief: share.Amount(month.FamilyRelief),
		NetPay: share.Amount(month.NetPay),
	}
	partDays := sliceDays(share, row)
	part.DaysWorked = partDays
	view.Cumuls = []PayslipCumulsRow{
		{fmt.Sprintf("Du %02d au %02d", slice.StartDay, slice.EndDay), part, partDays},
		{"Mois entier", month, monthDays(row)},
	}
	view.NetPay = share.Amount(row.NetPay)
	view.Note = fmt.Sprintf("Bulletin partiel du %s au %s : montants du mois au prorata de %d jour(s) d'emploi sur %d, arrondis ligne par ligne. "+
		"Acompte non enregistré comme payé : le bulletin du mois entier fait foi.", view.From, view.To, share.Days(), share.Total)
	return view
}

// FileName is the suggested file name of the bulletin PDF (« -J01A15 » for a
// part-month bulletin).
func (slip Payslip) FileName() string {
	if slip.Slice == nil {
		return PayslipFileName(slip.Period, slip.Row.Employee)
	}
	return PayslipFileName(fmt.Sprintf("%s-J%02dA%02d", slip.Period, slip.Slice.StartDay, slip.Slice.EndDay), slip.Row.Employee)
}

// PayslipLine is one rubric of the bulletin.
type PayslipLine struct {
	Code         string `json:"code"`
	Label        string `json:"label"`
	Number       string `json:"number,omitempty"`
	Base         int64  `json:"base,omitempty"`
	Rate         string `json:"rate,omitempty"`
	Gain         int64  `json:"gain,omitempty"`
	Deduction    int64  `json:"deduction,omitempty"`
	EmployerRate string `json:"employerRate,omitempty"`
	Employer     int64  `json:"employer,omitempty"`
	Total        bool   `json:"total,omitempty"`
}

const cnssCap = 600_000

// PayslipFooter is the legal reminder printed at the foot of every bulletin.
const PayslipFooter = "Pour vous aider à faire valoir vos droits, conservez ce bulletin de paie sans limitation de durée."

var frenchMonths = []string{"Janvier", "Février", "Mars", "Avril", "Mai", "Juin", "Juillet", "Août", "Septembre", "Octobre", "Novembre", "Décembre"}

func amountFR(centimes int64) string {
	if centimes == 0 {
		return ""
	}
	return strings.TrimSuffix(mad(centimes), " MAD")
}

func pctBP(bp int) string {
	return strings.Replace(strconv.FormatFloat(float64(bp)/100, 'f', 3, 64), ".", ",", 1)
}

// base3FR prints a Base cell with three decimals: 3 431,270.
func base3FR(centimes int64) string {
	if s := amountFR(centimes); s != "" {
		return s + "0"
	}
	return ""
}

// fixed2 prints days and hours with two decimals and the French comma: 26,00.
// monthDays is the row's days worked to the half day (25,5).
func monthDays(row payroll.Result) float64 {
	return float64(row.Employee.DaysWorkedHalves()) / 2
}

// sliceDays is the month's days worked prorated to a part-month slice, in
// half days, rounded cumulatively (consecutive slices sum to the month).
func sliceDays(share exporter.DayShare, row payroll.Result) float64 {
	return float64(share.Amount(int64(row.Employee.DaysWorkedHalves()))) / 2
}

func fixed2(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)
}

func baseSalary(row payroll.Result) int64 {
	// Itemized pay (base, net → brut, hourly, daily): the engine's prorated
	// base, 0 included (0 days); the typed-gross fallback below would count
	// overtime and seniority a second time.
	if row.BaseProrated > 0 || row.Employee.Itemized() {
		return row.BaseProrated
	}
	e := row.Employee
	return e.GrossCentimes - e.ExemptCentimes - row.TaxableGains
}

func taxableOf(row payroll.Result) int64 {
	if row.TaxableGross != 0 {
		return row.TaxableGross
	}
	return row.Employee.GrossCentimes - row.Employee.ExemptCentimes
}

// PayslipLines builds the rubric lines of a calculated row.
func PayslipLines(row payroll.Result) []PayslipLine {
	e := row.Employee
	taxable := taxableOf(row)
	cnssBase := min(taxable, cnssCap)
	base := baseSalary(row)
	lines := []PayslipLine{{Code: "30", Label: "Salaire de Base", Number: fixed2(monthDays(row)), Gain: base}}
	if e.HourlyPaid {
		// Payé à l'heure: hours × hourly rate.
		lines[0] = PayslipLine{Code: "30", Label: "Salaire horaire", Number: fixed2(float64(row.HoursHundredths) / 100),
			Rate: amountFR(e.HourlyRateCentimes), Gain: base}
	} else if e.DailyPaid {
		// Payé à la journée: paid days (half days included) × daily rate.
		lines[0] = PayslipLine{Code: "30", Label: "Salaire journalier", Number: fixed2(monthDays(row)),
			Rate: amountFR(e.DailyRateCentimes), Gain: base}
	}
	hours := []struct {
		code, label string
		h           float64
	}{{"110", "Heures sup. 25 %", e.OvertimeHours25}, {"120", "Heures sup. 50 %", e.OvertimeHours50}, {"130", "Heures sup. 100 %", e.OvertimeHours100}}
	if row.OvertimePay > 0 {
		used := hours[:0:0]
		total := 0.0
		for _, h := range hours {
			total += h.h
			if h.h > 0 {
				used = append(used, h)
			}
		}
		if len(used) == 1 {
			lines = append(lines, PayslipLine{Code: used[0].code, Label: used[0].label, Number: fixed2(used[0].h), Gain: row.OvertimePay})
		} else {
			lines = append(lines, PayslipLine{Code: "100", Label: "Heures supplémentaires", Number: fixed2(total), Gain: row.OvertimePay})
		}
	}
	if row.SeniorityBonus > 0 {
		seniorityBase := row.SeniorityBase
		if seniorityBase == 0 { // rows computed before v0.5.30
			seniorityBase = base + row.OvertimePay
		}
		lines = append(lines, PayslipLine{Code: "200", Label: "Prime d'ancienneté", Base: seniorityBase, Rate: pctBP(row.SeniorityRateBP), Gain: row.SeniorityBonus})
	}
	itemExempt := int64(0)
	for _, item := range e.Items {
		if item.Kind == "gain" {
			label := item.Label
			if !item.Taxable {
				label += " (exonérée)"
				itemExempt += item.AmountCentimes
			}
			lines = append(lines, PayslipLine{Code: item.Code, Label: label, Gain: item.AmountCentimes})
		}
	}
	if legacy := e.ExemptCentimes - itemExempt; legacy > 0 {
		lines = append(lines, PayslipLine{Code: "5010", Label: "Indemnité de Transport / Exonéré", Gain: legacy})
	}
	lines = append(lines, PayslipLine{Label: "Total Brut", Gain: e.GrossCentimes, Total: true})
	// Employer side as printed: CNSS and the AMO 2,26 % share only. The AMO
	// participation (1,85 %), allocations familiales and taxe de formation
	// professionnelle stay in the calculation, accounting and exports; the
	// bulletin does not print them (display only).
	employerAMO := EmployerAMOShare(taxable)
	lines = append(lines,
		PayslipLine{Code: "7010", Label: "Cotisation CNSS", Base: cnssBase, Rate: "4,480", Deduction: row.EmployeeCNSS, EmployerRate: "8,980", Employer: row.EmployerCNSS},
		PayslipLine{Code: "7020", Label: "Cotisation AMO", Base: taxable, Rate: "2,260", Deduction: row.EmployeeAMO, EmployerRate: "2,260", Employer: employerAMO})
	if row.EmployeeCIMR > 0 {
		lines = append(lines, PayslipLine{Code: "7030", Label: "Cotisation CIMR", Base: taxable, Rate: pctBP(e.CIMRRateBP), Deduction: row.EmployeeCIMR})
	}
	if row.MutuelleEmployee > 0 {
		lines = append(lines, PayslipLine{Code: "7040", Label: "Mutuelle", Deduction: row.MutuelleEmployee})
	}
	social := row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
	lines = append(lines, PayslipLine{Label: "Total Cotisations", Deduction: social, Employer: row.EmployerCNSS + employerAMO, Total: true})
	if row.ProfessionalExpense > 0 {
		lines = append(lines, PayslipLine{Code: "7950", Label: "Frais professionnels (déduits de l'IR)", Number: amountFR(row.ProfessionalExpense)})
	}
	igr := PayslipLine{Code: "8010", Label: "Prélèvement IGR", Base: row.NetTaxable, Deduction: row.IncomeTax}
	if e.Dependants > 0 {
		igr.Number = fmt.Sprintf("%d pers.", e.Dependants)
	}
	lines = append(lines, igr)
	if e.AdvanceCentimes > 0 {
		lines = append(lines, PayslipLine{Code: "9000", Label: "Avance sur Salaire", Deduction: e.AdvanceCentimes})
	}
	for _, item := range e.Items {
		if item.Kind == "deduction" {
			lines = append(lines, PayslipLine{Code: item.Code, Label: item.Label, Deduction: item.AmountCentimes})
		}
	}
	return withoutZeroLines(lines)
}

// EmployerAMOShare is the employer AMO printed on the bulletin: the 2,26 %
// share of the AMO base, rounded to the centime. The engine's EmployerAMO
// (4,11 % = 2,26 % + 1,85 % participation) is unchanged; display only.
func EmployerAMOShare(taxable int64) int64 {
	if taxable <= 0 {
		return 0
	}
	return (taxable*payroll.EmployeeAMORateBP + 5_000) / 10_000
}

// withoutZeroLines drops the rubrics with nothing to print for this employee
// and month (IR at 0, no CIMR, no overtime…). Totals stay; the 7950 line
// carries its amount in Number.
func withoutZeroLines(lines []PayslipLine) []PayslipLine {
	out := lines[:0]
	for _, l := range lines {
		if l.Total || l.Gain != 0 || l.Deduction != 0 || l.Employer != 0 || (l.Code == "7950" && l.Number != "") {
			out = append(out, l)
		}
	}
	return out
}

// PeriodCumuls are the monthly figures in the cumuls shape.
func PeriodCumuls(row payroll.Result) PayslipCumuls {
	return PayslipCumuls{
		Gross: row.Employee.GrossCentimes, NetTaxable: row.NetTaxable,
		EmployeeSocial: row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee,
		CNSSBase:       min(taxableOf(row), cnssCap), IncomeTax: row.IncomeTax, FamilyRelief: row.FamilyRelief,
		DaysWorked: monthDays(row), NetPay: row.NetPay,
	}
}

// PayslipField is one cell of the employee identity grid of the built-in
// payslip. Twin of payslipIdentity in frontend/src/payslip.tsx (both pinned
// by the "identity" entry of testdata/payslip-lines*.json).
type PayslipField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// PayslipIdentity lists what the built-in payslip prints about the employee:
// the mentions of arrêté 346-05 (art. 370 Code du travail) plus what the
// employee needs to check the pay. Birth date, CIN, sex, marital status,
// children count and the full RIB are left out (loi 09-08 art. 3, data
// minimisation); exports keep the full data.
func PayslipIdentity(e payroll.Employee) []PayslipField {
	fields := []PayslipField{{"N° CNSS", orText(strings.TrimSpace(e.CNSS), "Entrant")}}
	if d := shortDate(e.HireDate); d != "" {
		fields = append(fields, PayslipField{"Date d'embauche", d})
	}
	fields = append(fields, PayslipField{"Contrat", orText(strings.TrimSpace(e.ContractType), "CDI")},
		PayslipField{"Règlement", orText(strings.TrimSpace(e.PaymentMethod), "Virement")})
	if a := maskedAccount(e); a != "" {
		fields = append(fields, PayslipField{"Compte", a})
	}
	if v := setNumber(e.MutuelleNumber); v != "" {
		fields = append(fields, PayslipField{"N° Mutuelle", v})
	}
	if v := setNumber(e.CIMRNumber); v != "" {
		fields = append(fields, PayslipField{"N° CIMR", v})
	}
	return append(fields, PayslipField{"Nb déductions", strconv.Itoa(e.Dependants)})
}

// PayslipName is the employee line of the band: a civility only when the sex
// is set.
func PayslipName(e payroll.Employee) string {
	name := strings.TrimSpace(strings.ToUpper(e.LastName) + " " + e.FirstName)
	switch e.Gender {
	case "F":
		return "Mme " + name
	case "M":
		return "M. " + name
	}
	return name
}

// maskedAccount is the bank name and the last 4 digits of the RIB for a
// transfer, nothing for cash or cheque.
func maskedAccount(e payroll.Employee) string {
	if !e.PaidByTransfer() {
		return ""
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, e.RIB)
	parts := []string{}
	if b := strings.TrimSpace(e.BankName); b != "" {
		parts = append(parts, b)
	}
	if len(digits) >= 4 {
		parts = append(parts, "•••• "+digits[len(digits)-4:])
	}
	return strings.Join(parts, " ")
}

// setNumber is a membership number, empty when unset or "0".
func setNumber(v string) string {
	v = strings.TrimSpace(v)
	if strings.Trim(v, "0") == "" {
		return ""
	}
	return v
}

func shortDate(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return ""
	}
	return t.Format("02/01/06")
}

// PayslipFileName is the suggested file name of a payslip PDF.
func PayslipFileName(period string, e payroll.Employee) string {
	return SafeFileName(fmt.Sprintf("Bulletin_%s_%s_%s", period, strings.ToUpper(e.LastName), e.FirstName)) + ".pdf"
}

// Payslip sheets: portrait A4 cut into two A5 halves, the classic « deux
// bulletins par page ». The bulletin is the built-in document of the app: it
// never prints the letterhead (logo, header band, designed frames, footer
// line); the employer identity it legally needs comes from the company (or the
// site's company) settings.
const (
	sheetHalfMM  = 297.0 / 2 // the cut line
	halfTopMM    = 8.0       // sheet top or cut line → bulletin
	halfBottomMM = 7.0       // bulletin → cut line or sheet bottom
	fullTopMM    = 10.0      // a bulletin too tall for a half: full page
	fullBottomMM = 12.0
	payslipMinPt = 7.0 // smallest text printed on a bulletin
)

// halfAvailMM is the height a bulletin may take in one half.
const halfAvailMM = sheetHalfMM - halfTopMM - halfBottomMM

// Where a bulletin prints.
const (
	slotTop    = iota // starts a sheet, top half
	slotBottom        // bottom half of the current sheet
	slotFull          // too tall for a half: its own page(s)
)

// planPayslipSheets pairs the bulletins two per sheet in their order (never
// reordered): fits[i] tells whether bulletin i fits a half. A bulletin that
// does not fit closes the current sheet and takes its own page(s); the last
// sheet holds one bulletin when the count is odd.
func planPayslipSheets(fits []bool) []int {
	slots := make([]int, len(fits))
	topUsed := false // the current sheet's top half holds a bulletin, bottom free
	for i, fit := range fits {
		switch {
		case !fit:
			slots[i], topUsed = slotFull, false
		case topUsed:
			slots[i], topUsed = slotBottom, false
		default:
			slots[i], topUsed = slotTop, true
		}
	}
	return slots
}

// slipCompany is the employer printed on a bulletin: the site's company when
// the site is a separate company. Payslip.Letterhead is ignored.
func slipCompany(company Company, slip Payslip) Company {
	if slip.Company != nil {
		return *slip.Company
	}
	return company
}

// payslipMeasurer lays bulletins out on a scratch document to read their
// height: the same drawing code, so the measure cannot drift from the print.
type payslipMeasurer struct {
	page    PageSetup
	company Company
	w       *writer
}

func (m *payslipMeasurer) height(slip Payslip, company Company) float64 {
	if m.w == nil || m.w.f.PageCount() >= 100 { // bound the scratch document
		m.w = newWriter(m.page, m.company, Letterhead{}, false, false)
		m.w.noFooter = true
	}
	m.w.newPage()
	m.w.y, m.w.bottom = 0, math.Inf(1)
	m.w.payslip(slip, company)
	return m.w.y
}

// RenderPayslipsPDF renders the bulletins two per portrait A4 sheet (A5 halves
// with a dashed cut line between them); a single bulletin prints in the top
// half. A bulletin too tall for a half gets a full page (continued on the next
// page when needed), never clipped. The letterhead argument is ignored: the
// built-in bulletin prints no letterhead.
func RenderPayslipsPDF(company Company, _ Letterhead, slips []Payslip) (PDF, error) {
	if len(slips) == 0 {
		return PDF{}, errors.New("aucun bulletin à imprimer")
	}
	for _, slip := range slips {
		if _, err := time.Parse("2006-01", slip.Period); err != nil {
			return PDF{}, fmt.Errorf("période invalide: %q", slip.Period)
		}
	}
	page := PageSetup{MarginTop: halfTopMM, MarginRight: 10, MarginBottom: halfBottomMM, MarginLeft: 10, FontFamily: "Arial", FontSize: 8}
	w := newWriter(page, company, Letterhead{}, false, false)
	w.noFooter = true
	measure := &payslipMeasurer{page: page, company: company}
	fits := make([]bool, len(slips))
	for i, slip := range slips {
		fits[i] = measure.height(slip, slipCompany(company, slip)) <= halfAvailMM+0.01
	}
	for i, slot := range planPayslipSheets(fits) {
		slip := slips[i]
		switch slot {
		case slotTop:
			w.newPage()
			w.cutLine()
			w.y, w.bottom = halfTopMM, sheetHalfMM-halfBottomMM
		case slotBottom:
			w.y, w.bottom = sheetHalfMM+halfTopMM, w.pageH-halfBottomMM
		case slotFull:
			w.newPage()
			w.y, w.bottom = fullTopMM, w.pageH-fullBottomMM
			w.paged = true
		}
		w.top = w.y
		w.payslip(slip, slipCompany(company, slip))
		w.paged = false
	}
	title := "Bulletins de paie " + slips[0].Period
	if len(slips) == 1 {
		e := slips[0].Row.Employee
		title = fmt.Sprintf("Bulletin de paie %s %s %s", slips[0].Period, strings.ToUpper(e.LastName), e.FirstName)
	}
	return w.output(title)
}

// cutLine draws the dashed hairline between the two halves of a sheet.
func (w *writer) cutLine() {
	w.f.SetLineWidth(0.1)
	w.f.SetDrawColor(150, 150, 150)
	w.f.SetDashPattern([]float64{1.6, 1.2}, 0)
	w.f.Line(5, sheetHalfMM, w.pageW-5, sheetHalfMM)
	w.f.SetDashPattern([]float64{}, 0)
}

// cellClipped is a test hook: called with the text of a bulletin cell that
// did not fit its column and was cut.
var cellClipped func(text string)

type gridCell struct {
	text  string
	align string // L, C, R
	bold  bool
	fill  bool
}

func (w *writer) gridRow(x float64, widths []float64, cells []gridCell, height, size float64) {
	for i, c := range cells {
		if i >= len(widths) {
			break
		}
		style := resolvedStyle{family: "Helvetica", size: size, bold: c.bold}
		w.setFont(style)
		w.f.SetLineWidth(0.15)
		w.setDrawColor(colorBorder)
		if c.fill {
			w.setFillColor(colorHeadBg)
		}
		align := c.align
		if align == "" {
			align = "L"
		}
		text := w.text(c.text)
		// A long value (bank name, RIB) shrinks down to 70 % before being cut.
		for fit := size; w.f.GetStringWidth(text) > widths[i]-1.2 && fit > size*0.7; {
			fit -= 0.25
			w.setFont(resolvedStyle{family: "Helvetica", size: fit, bold: c.bold})
		}
		if cellClipped != nil && w.f.GetStringWidth(text) > widths[i]-1.2 {
			cellClipped(c.text)
		}
		for w.f.GetStringWidth(text) > widths[i]-1.2 && len(text) > 1 {
			text = text[:len(text)-1]
		}
		w.f.SetXY(x, w.y)
		w.f.CellFormat(widths[i], height, text, "1", 0, align+"M", c.fill, 0, "")
		x += widths[i]
	}
	w.y += height
}

// cellLines word-wraps a cell (UTF-8 in, Windows-1252 out) to avail mm in the
// current font: a word wider than the cell is broken between characters, so
// nothing is ever cut. Only ASCII spaces break lines: the thousands separator
// of an amount keeps it on one line.
func (w *writer) cellLines(text string, avail float64) []string {
	var lines []string
	current := ""
	push := func(word string) {
		if current != "" && w.f.GetStringWidth(current+" "+word) <= avail {
			current += " " + word
			return
		}
		if current != "" {
			lines = append(lines, current)
		}
		current = word
	}
	for _, word := range strings.Split(text, " ") {
		if word == "" {
			continue
		}
		word = w.text(word)
		for len(word) > 1 && w.f.GetStringWidth(word) > avail {
			n := 1
			for n < len(word)-1 && w.f.GetStringWidth(word[:n+1]) <= avail {
				n++
			}
			// Prefer breaking after a hyphen or a slash (MU-2048 / 123).
			if cut := strings.LastIndexAny(word[:n], "-/"); cut > 0 {
				n = cut + 1
			}
			push(word[:n])
			lines, current = append(lines, current), ""
			word = word[n:]
		}
		push(word)
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

const cellPadMM = 1.0 // vertical padding of a wrapped row

func cellLineH(size float64) float64 { return size * ptToMM * 1.18 }

// rowLayout wraps every cell of a row and returns the lines and the row height.
func (w *writer) rowLayout(widths []float64, cells []gridCell, size, minH float64) ([][]string, float64) {
	all := make([][]string, len(cells))
	most := 1
	for i, c := range cells {
		if i >= len(widths) {
			break
		}
		w.setFont(resolvedStyle{family: "Helvetica", size: size, bold: c.bold})
		all[i] = w.cellLines(c.text, widths[i]-2*w.f.GetCellMargin())
		most = max(most, len(all[i]))
	}
	return all, math.Max(minH, float64(most)*cellLineH(size)+cellPadMM)
}

// wrapRow draws a row of bordered cells whose text wraps (never shrinks below
// size, never cut); the row is as tall as its tallest cell.
func (w *writer) wrapRow(x float64, widths []float64, cells []gridCell, size, minH float64) {
	all, height := w.rowLayout(widths, cells, size, minH)
	w.drawRow(x, widths, cells, all, size, height)
}

func (w *writer) drawRow(x float64, widths []float64, cells []gridCell, all [][]string, size, height float64) {
	lineH := cellLineH(size)
	w.f.SetLineWidth(0.15)
	w.setDrawColor(colorBorder)
	for i, c := range cells {
		if i >= len(widths) {
			break
		}
		if c.fill {
			w.setFillColor(colorHeadBg)
			w.f.Rect(x, w.y, widths[i], height, "FD")
		} else {
			w.f.Rect(x, w.y, widths[i], height, "D")
		}
		w.setFont(resolvedStyle{family: "Helvetica", size: size, bold: c.bold})
		align := c.align
		if align == "" {
			align = "L"
		}
		avail := widths[i] - 2*w.f.GetCellMargin()
		top := w.y + (height-float64(len(all[i]))*lineH)/2
		for j, line := range all[i] {
			if cellClipped != nil && w.f.GetStringWidth(line) > avail+0.01 {
				cellClipped(c.text)
			}
			w.f.SetXY(x, top+float64(j)*lineH)
			w.f.CellFormat(widths[i], lineH, line, "", 0, align+"M", false, 0, "")
		}
		x += widths[i]
	}
	w.y += height
}

func scaled(units []float64, width float64) []float64 {
	out := make([]float64, len(units))
	scale := width / sum(units)
	for i, u := range units {
		out[i] = u * scale
	}
	return out
}

// payslip draws one bulletin from w.y down and leaves w.y under it. In paged
// mode (a full page) the rubrics continue on a new page when the page is full.
func (w *writer) payslip(slip Payslip, company Company) {
	row := slip.Row
	e := row.Employee
	view := ViewOf(slip)
	x, width := w.left, w.right-w.left
	top := w.y
	// Narrow cell padding: a CNSS number, a date or a RIB stays on one line.
	margin := w.f.GetCellMargin()
	w.f.SetCellMargin(0.6)
	defer w.f.SetCellMargin(margin)
	w.setTextColor(colorInk)
	// Title box (right).
	boxW, boxH := 72.0, 14.0
	boxX := w.right - boxW
	w.f.SetLineWidth(0.3)
	w.setDrawColor(colorNavy)
	w.f.Rect(boxX, top, boxW, boxH, "D")
	w.f.SetXY(boxX, top+1.2)
	w.setFont(resolvedStyle{family: "Helvetica", size: 11, bold: true})
	w.setTextColor(colorNavy)
	w.f.CellFormat(boxW, 5, w.text("BULLETIN DE PAIE"), "", 2, "C", false, 0, "")
	w.setTextColor(colorInk)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5})
	w.f.SetX(boxX)
	w.f.CellFormat(boxW, 3.4, w.text(fmt.Sprintf("Période du %s au %s", view.From, view.To)), "", 2, "C", false, 0, "")
	w.f.SetX(boxX)
	w.f.CellFormat(boxW, 3.4, w.text("Paie du mois de : "+view.MonthLabel), "", 2, "C", false, 0, "")
	// Employer identity (left), from the company settings: wraps, never runs
	// under the title box.
	textW := boxX - x - 4
	name := orText(company.Name, "Raison sociale à renseigner")
	w.f.SetXY(x, top)
	w.setFont(resolvedStyle{family: "Helvetica", size: 10, bold: true})
	w.f.MultiCell(textW, 4.3, w.text(name), "", "L", false)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5})
	w.setTextColor(colorMuted)
	if a := addressLine(company); a != "" {
		w.f.SetX(x)
		w.f.MultiCell(textW, 3.3, w.text(a), "", "L", false)
	}
	if ids := companyIDs(company); ids != "" {
		w.f.SetX(x)
		w.f.MultiCell(textW, 3.3, w.text(ids), "", "L", false)
	}
	w.setTextColor(colorInk)
	w.y = math.Max(top+boxH, w.f.GetY()) + 2
	// Employee band.
	job := e.JobTitle
	if e.Department != "" {
		job += " · " + e.Department
	}
	matricule := w.text("Matricule " + e.ID)
	w.setFont(resolvedStyle{family: "Helvetica", size: 9.5, bold: true})
	matW := w.f.GetStringWidth(matricule) + 2
	bandTextW := width - matW - 6
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5})
	jobLines := w.f.SplitLines([]byte(w.text(job)), bandTextW)
	if strings.TrimSpace(job) == "" {
		jobLines = nil
	}
	bandH := 1 + 4.2 + float64(len(jobLines))*3.2 + 1
	w.setFillColor(colorHeadBg)
	w.f.Rect(x, w.y, width, bandH, "F")
	w.f.SetXY(x+2, w.y+1)
	w.setFont(resolvedStyle{family: "Helvetica", size: 9.5, bold: true})
	w.f.MultiCell(bandTextW, 4.2, w.text(PayslipName(e)), "", "L", false)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5})
	for _, l := range jobLines {
		w.f.SetX(x + 2)
		w.f.CellFormat(bandTextW, 3.2, string(l), "", 2, "L", false, 0, "")
	}
	w.setFont(resolvedStyle{family: "Helvetica", size: 9.5, bold: true})
	w.f.SetXY(w.right-matW-2, w.y+1)
	w.f.CellFormat(matW, 4.2, matricule, "", 0, "R", false, 0, "")
	w.y += bandH + 1.5
	// Identification grid.
	fields := PayslipIdentity(e)
	cells := make([]gridCell, 0, len(fields))
	for _, f := range fields {
		cells = append(cells, gridCell{text: f.Label, align: "C", bold: true, fill: true})
	}
	gridW := w.identityWidths(fields, width)
	w.wrapRow(x, gridW, cells, payslipMinPt, 3.8)
	cells = cells[:0]
	for _, f := range fields {
		cells = append(cells, gridCell{text: f.Value, align: "C"})
	}
	w.wrapRow(x, gridW, cells, payslipMinPt, 4)
	w.y += 2
	// Rubric lines.
	lineW := scaled([]float64{11, 60, 17, 20, 12, 20, 20, 12, 18}, width)
	const headRowH = 3.8
	rubricHead := func() {
		headY := w.y
		groupX := x + lineW[0] + lineW[1] + lineW[2] + lineW[3]
		w.wrapRow(x, lineW[:4], []gridCell{{text: "N°", align: "C", bold: true, fill: true}, {text: "Désignation", align: "C", bold: true, fill: true},
			{text: "Nombre", align: "C", bold: true, fill: true}, {text: "Base", align: "C", bold: true, fill: true}}, payslipMinPt, 2*headRowH)
		w.y = headY
		w.wrapRow(groupX, []float64{lineW[4] + lineW[5] + lineW[6], lineW[7] + lineW[8]}, []gridCell{{text: "Part salariale", align: "C", bold: true, fill: true},
			{text: "Part patronale", align: "C", bold: true, fill: true}}, payslipMinPt, headRowH)
		w.wrapRow(groupX, lineW[4:], []gridCell{{text: "Taux", align: "C", bold: true, fill: true}, {text: "Gain", align: "C", bold: true, fill: true},
			{text: "Retenue", align: "C", bold: true, fill: true}, {text: "Taux", align: "C", bold: true, fill: true}, {text: "Retenue", align: "C", bold: true, fill: true}}, payslipMinPt, headRowH)
	}
	// continued starts a new page for the rest of a bulletin (paged mode only).
	continued := func(need float64) bool {
		if !w.paged || w.y+need <= w.bottom {
			return false
		}
		w.newPage()
		w.y, w.bottom = fullTopMM, w.pageH-fullBottomMM
		w.setFont(resolvedStyle{family: "Helvetica", size: 8, bold: true})
		w.f.SetXY(x, w.y)
		w.f.CellFormat(width, 4, w.text(fmt.Sprintf("Bulletin de paie %s · %s %s · Matricule %s (suite)", view.MonthLabel, strings.ToUpper(e.LastName), e.FirstName, e.ID)), "", 0, "L", false, 0, "")
		w.y += 6
		return true
	}
	rubricHead()
	for _, l := range view.Lines {
		cells := []gridCell{{text: l.Code, align: "C", fill: l.Total}, {text: l.Label, bold: l.Total, fill: l.Total}, {text: l.Number, align: "R", fill: l.Total},
			{text: base3FR(l.Base), align: "R", fill: l.Total}, {text: l.Rate, align: "R", fill: l.Total}, {text: amountFR(l.Gain), align: "R", bold: l.Total, fill: l.Total},
			{text: amountFR(l.Deduction), align: "R", bold: l.Total, fill: l.Total}, {text: l.EmployerRate, align: "R", fill: l.Total},
			{text: amountFR(l.Employer), align: "R", bold: l.Total, fill: l.Total}}
		all, h := w.rowLayout(lineW, cells, 7.5, 4)
		if continued(h) {
			rubricHead()
		}
		w.drawRow(x, lineW, cells, all, 7.5, h)
	}
	w.y += 2
	// Cumuls and net to pay.
	netW := 33.0
	cumW := scaled([]float64{20, 20, 20, 21, 20, 19, 21, 16}, width-netW)
	heads := []string{"Cumuls", "Salaire brut", "Net imposable", "Charges salariales", "Base CNSS", "Retenue IGR", "Déd. Charges Familiales", "Nbre jours travaillé"}
	headCells := make([]gridCell, len(heads))
	for i, h := range heads {
		headCells[i] = gridCell{text: h, align: "C", bold: true, fill: true}
	}
	headLines, headH := w.rowLayout(cumW, headCells, payslipMinPt, 4)
	zero := func(v int64) string {
		if v == 0 {
			return "0,00"
		}
		return amountFR(v)
	}
	type cumRow struct {
		cells []gridCell
		lines [][]string
		h     float64
	}
	rows := []cumRow{}
	cumH := headH
	for _, r := range view.Cumuls {
		cells := []gridCell{{text: r.Label, bold: true, fill: true}, {text: zero(r.Cumuls.Gross), align: "R"}, {text: zero(r.Cumuls.NetTaxable), align: "R"},
			{text: zero(r.Cumuls.EmployeeSocial), align: "R"}, {text: zero(r.Cumuls.CNSSBase), align: "R"}, {text: zero(r.Cumuls.IncomeTax), align: "R"},
			{text: zero(r.Cumuls.FamilyRelief), align: "R"}, {text: fixed2(r.Days), align: "R"}}
		lines, h := w.rowLayout(cumW, cells, 7.5, 4)
		rows = append(rows, cumRow{cells, lines, h})
		cumH += h
	}
	cumH = math.Max(cumH, 14)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5, bold: true})
	noteLines := 0
	if view.Note != "" {
		noteLines = len(w.f.SplitLines([]byte(w.text(view.Note)), width))
	}
	continued(cumH + 1.5 + float64(noteLines)*3.2 + 4)
	cumY := w.y
	w.drawRow(x, cumW, headCells, headLines, payslipMinPt, headH)
	for _, r := range rows {
		w.drawRow(x, cumW, r.cells, r.lines, 7.5, r.h)
	}
	netX := w.right - netW
	w.f.SetLineWidth(0.4)
	w.setDrawColor(colorNavy)
	w.setFillColor(colorHeadBg)
	w.f.Rect(netX, cumY, netW, cumH, "FD")
	w.f.SetXY(netX, cumY+cumH/2-5)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5, bold: true})
	w.setTextColor(colorNavy)
	w.f.CellFormat(netW, 3.6, w.text("NET À PAYER"), "", 2, "C", false, 0, "")
	w.f.SetX(netX)
	w.setFont(resolvedStyle{family: "Helvetica", size: 10.5, bold: true})
	net := amountFR(view.NetPay)
	if net == "" {
		net = "0,00"
	}
	w.f.CellFormat(netW, 6, w.text(net+" MAD"), "", 2, "C", false, 0, "")
	w.setTextColor(colorInk)
	w.y = cumY + cumH + 1.5
	// Part-month note and legal mention.
	if view.Note != "" {
		w.setFont(resolvedStyle{family: "Helvetica", size: 7.5, bold: true})
		w.f.SetXY(x, w.y)
		w.f.MultiCell(width, 3.2, w.text(view.Note), "", "L", false)
		w.y = w.f.GetY() + 0.8
	}
	w.setFont(resolvedStyle{family: "Helvetica", size: payslipMinPt, italic: true})
	w.setTextColor(colorMuted)
	w.f.SetXY(x, w.y)
	w.f.MultiCell(width, 3.1, w.text(PayslipFooter), "", "C", false)
	w.setTextColor(colorInk)
	w.y = w.f.GetY()
}

func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

// identityWidths sizes each identity column to its widest text (label in
// bold or value) so nothing wraps, then shares the rest of the width in
// proportion. Only an overfull row shrinks below the natural widths.
func (w *writer) identityWidths(fields []PayslipField, width float64) []float64 {
	natural := make([]float64, len(fields))
	pad := 2*w.f.GetCellMargin() + 1.5
	for i, f := range fields {
		w.setFont(resolvedStyle{family: "Helvetica", size: payslipMinPt, bold: true})
		natural[i] = w.f.GetStringWidth(w.text(f.Label))
		w.setFont(resolvedStyle{family: "Helvetica", size: payslipMinPt})
		natural[i] = math.Max(natural[i], w.f.GetStringWidth(w.text(f.Value))) + pad
	}
	return scaled(natural, width)
}

// companyIDs is the employer identifiers line; an empty identifier is left
// out, never printed as a dash.
func companyIDs(c Company) string {
	ids := []string{}
	for _, id := range [][2]string{{"N° CNSS", c.AffiliateCNSS}, {"ICE", c.ICE}, {"RC", c.RC}, {"IF", c.IF}} {
		if v := strings.TrimSpace(id[1]); v != "" {
			ids = append(ids, id[0]+" : "+v)
		}
	}
	return strings.Join(ids, " · ")
}

func orText(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// SafeFileName keeps letters, digits, '-' and '_' (accents stripped).
func SafeFileName(name string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range name {
		r = stripAccent(r)
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
			lastUnderscore = false
		default:
			if !lastUnderscore && b.Len() > 0 {
				b.WriteRune('_')
				lastUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "document"
	}
	if len(out) > 120 {
		out = out[:120]
	}
	return out
}

func stripAccent(r rune) rune {
	if r < 0x80 {
		return r
	}
	const from, to = "àâäáãåçéèêëíìîïñóòôöõúùûüýÿÀÂÄÁÃÅÇÉÈÊËÍÌÎÏÑÓÒÔÖÕÚÙÛÜÝ", "aaaaaaceeeeiiiinooooouuuuyyAAAAAACEEEEIIIINOOOOOUUUUY"
	fromRunes := []rune(from)
	for i, f := range fromRunes {
		if f == r {
			return rune(to[i])
		}
	}
	return '_'
}

// DocumentFileName is the suggested name of an HR document PDF, e.g.
// "Attestation_travail_BENNANI_Aicha_2026-12-12.pdf".
func DocumentFileName(kind, title string, e payroll.Employee, issueDate string) string {
	prefix := map[string]string{
		KindAttestationTravail: "Attestation_travail", KindAttestationSalaire: "Attestation_salaire",
		KindCertificatTravail: "Certificat_travail", KindSoldeToutCompte: "Recu_solde_tout_compte",
	}[kind]
	if prefix == "" {
		prefix = title
	}
	if issueDate == "" {
		issueDate = time.Now().Format("2006-01-02")
	}
	return SafeFileName(fmt.Sprintf("%s_%s_%s_%s", prefix, strings.ToUpper(e.LastName), e.FirstName, issueDate)) + ".pdf"
}
