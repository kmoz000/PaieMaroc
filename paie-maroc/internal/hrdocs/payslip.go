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
	DaysWorked     int   `json:"daysWorked"`
	NetPay         int64 `json:"netPay"`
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
		view.Cumuls = []PayslipCumulsRow{{"Période", month, float64(month.DaysWorked)}, {"Année", year, float64(year.DaysWorked)}}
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
		case line.Number != "":
			// Days and hours (two decimals) are prorated in hundredths.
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
	partDays := float64(share.Amount(int64(month.DaysWorked)*100)) / 100
	part.DaysWorked = int(partDays)
	view.Cumuls = []PayslipCumulsRow{
		{fmt.Sprintf("Du %02d au %02d", slice.StartDay, slice.EndDay), part, partDays},
		{"Mois entier", month, float64(month.DaysWorked)},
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
func fixed2(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)
}

func baseSalary(row payroll.Result) int64 {
	if row.BaseProrated > 0 {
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
	lines := []PayslipLine{{Code: "30", Label: "Salaire de Base", Number: fixed2(float64(e.DaysWorked)), Gain: base}}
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
		igr.Number = fmt.Sprintf("%d pers. à charge", e.Dependants)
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
		DaysWorked: row.Employee.DaysWorked, NetPay: row.NetPay,
	}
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

// RenderPayslipsPDF renders one bulletin per page.
func RenderPayslipsPDF(company Company, letterhead Letterhead, slips []Payslip) (PDF, error) {
	if len(slips) == 0 {
		return PDF{}, errors.New("aucun bulletin à imprimer")
	}
	page := PageSetup{MarginTop: 10, MarginRight: 10, MarginBottom: 12, MarginLeft: 10, FontFamily: "Arial", FontSize: 8}
	// A designed footer is drawn by the writer; the classic one by payslip().
	w := newWriter(page, company, letterhead, letterhead.OnPayslips, letterhead.OnPayslips && letterhead.Layout.Active())
	w.headerEveryPage = true
	// The identity in use, by pointer: consecutive slips of one site share
	// it, so the writer switches only between sites.
	var currentCompany *Company
	var currentLetterhead *Letterhead
	for _, slip := range slips {
		if _, err := time.Parse("2006-01", slip.Period); err != nil {
			return PDF{}, fmt.Errorf("période invalide: %q", slip.Period)
		}
		// Sites that are separate companies print their own identity.
		if slip.Company != currentCompany || slip.Letterhead != currentLetterhead {
			currentCompany, currentLetterhead = slip.Company, slip.Letterhead
			slipCompany, slipLetterhead := company, letterhead
			if slip.Company != nil {
				slipCompany = *slip.Company
			}
			if slip.Letterhead != nil {
				slipLetterhead = *slip.Letterhead
			}
			w.setIdentity(slipCompany, slipLetterhead, slipLetterhead.OnPayslips, slipLetterhead.OnPayslips && slipLetterhead.Layout.Active())
		}
		w.headerEveryPage = true
		w.newPage()
		w.payslip(slip)
	}
	title := "Bulletins de paie " + slips[0].Period
	if len(slips) == 1 {
		e := slips[0].Row.Employee
		title = fmt.Sprintf("Bulletin de paie %s %s %s", slips[0].Period, strings.ToUpper(e.LastName), e.FirstName)
	}
	return w.output(title)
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

// headRow draws header cells whose label may wrap on two lines (centred,
// never cut): the cumuls titles are longer than their columns.
func (w *writer) headRow(x float64, widths []float64, labels []string, height, size float64) {
	w.setFont(resolvedStyle{family: "Helvetica", size: size, bold: true})
	w.f.SetLineWidth(0.15)
	w.setDrawColor(colorBorder)
	w.setFillColor(colorHeadBg)
	lineH := size * 0.3528 * 1.15
	for i, label := range labels {
		if i >= len(widths) {
			break
		}
		w.f.Rect(x, w.y, widths[i], height, "FD")
		// Greedy word wrap on the UTF-8 label, measured once encoded.
		var lines []string
		for _, word := range strings.Fields(label) {
			if n := len(lines); n > 0 && w.f.GetStringWidth(w.text(lines[n-1]+" "+word)) <= widths[i]-1.2 {
				lines[n-1] += " " + word
			} else {
				lines = append(lines, word)
			}
		}
		for _, line := range lines {
			if cellClipped != nil && w.f.GetStringWidth(w.text(line)) > widths[i]-1.2 {
				cellClipped(label)
			}
		}
		if len(lines) > 2 {
			if cellClipped != nil {
				cellClipped(label)
			}
			lines = lines[:2]
		}
		top := w.y + (height-float64(len(lines))*lineH)/2
		for j, line := range lines {
			w.f.SetXY(x, top+float64(j)*lineH)
			w.f.CellFormat(widths[i], lineH, w.text(line), "", 0, "CM", false, 0, "")
		}
		x += widths[i]
	}
	w.y += height
}

func (w *writer) payslip(slip Payslip) {
	row := slip.Row
	e := row.Employee
	view := ViewOf(slip)
	label := view.MonthLabel
	x, width := w.left, w.right-w.left
	top := w.y
	// Company block (left) unless the letterhead already shows it.
	w.setTextColor(colorInk)
	if !w.showHeader {
		w.f.SetXY(x, top)
		w.setFont(resolvedStyle{family: "Helvetica", size: 11, bold: true})
		name := e.ID
		name = w.company.Name
		if name == "" {
			name = "Raison sociale à renseigner"
		}
		w.f.CellFormat(width*0.55, 5, w.text(name), "", 2, "L", false, 0, "")
		w.setFont(resolvedStyle{family: "Helvetica", size: 8})
		w.setTextColor(colorMuted)
		if a := addressLine(w.company); a != "" {
			w.f.SetX(x)
			w.f.CellFormat(width*0.55, 4, w.text(a), "", 2, "L", false, 0, "")
		}
		ids := "N° CNSS : " + orDash(w.company.AffiliateCNSS)
		if w.company.ICE != "" {
			ids += " · ICE : " + w.company.ICE
		}
		w.f.SetX(x)
		w.f.CellFormat(width*0.55, 4, w.text(ids), "", 2, "L", false, 0, "")
		w.setTextColor(colorInk)
	}
	// Title box (right).
	boxW := width * 0.42
	boxX := w.right - boxW
	w.f.SetLineWidth(0.3)
	w.setDrawColor(colorNavy)
	w.f.Rect(boxX, top, boxW, 17, "D")
	w.f.SetXY(boxX, top+1.5)
	w.setFont(resolvedStyle{family: "Helvetica", size: 12, bold: true})
	w.setTextColor(colorNavy)
	w.f.CellFormat(boxW, 6, w.text("BULLETIN DE PAIE"), "", 2, "C", false, 0, "")
	w.setTextColor(colorInk)
	w.setFont(resolvedStyle{family: "Helvetica", size: 8})
	w.f.SetX(boxX)
	w.f.CellFormat(boxW, 4, w.text(fmt.Sprintf("Période du %s au %s", view.From, view.To)), "", 2, "C", false, 0, "")
	w.f.SetX(boxX)
	w.f.CellFormat(boxW, 4, w.text("Paie du mois de : "+label), "", 2, "C", false, 0, "")
	w.y = top + 20
	// Employee band.
	civ := "M."
	if e.Gender == "F" {
		civ = "Mme"
	}
	w.setFillColor(colorHeadBg)
	w.f.Rect(x, w.y, width, 9, "F")
	w.f.SetXY(x+2, w.y+0.8)
	w.setFont(resolvedStyle{family: "Helvetica", size: 10, bold: true})
	w.f.CellFormat(width-40, 4.2, w.text(fmt.Sprintf("%s %s %s", civ, strings.ToUpper(e.LastName), e.FirstName)), "", 2, "L", false, 0, "")
	w.f.SetX(x + 2)
	w.setFont(resolvedStyle{family: "Helvetica", size: 8})
	job := e.JobTitle
	if e.Department != "" {
		job += " · " + e.Department
	}
	w.f.CellFormat(width-40, 3.6, w.text(job), "", 0, "L", false, 0, "")
	w.f.SetXY(w.right-38, w.y+2)
	w.setFont(resolvedStyle{family: "Helvetica", size: 10, bold: true})
	w.f.CellFormat(36, 5, w.text("Matricule "+e.ID), "", 0, "R", false, 0, "")
	w.y += 11
	// Identification grid.
	gender := map[string]string{"F": "Féminin", "M": "Masculin"}[e.Gender]
	gridW := []float64{15, 11, 11, 13, 12, 35, 22, 11, 13, 12, 12, 6, 8, 9}
	scale := width / sum(gridW)
	for i := range gridW {
		gridW[i] *= scale
	}
	head := []string{"C.N.SS", "Dt.Naiss.", "Dt.Emb.", "CIN", "M.Rég", "N° Compte", "Banque", "Contrat", "N° Mutuelle", "N° CIMR", "Sexe", "S.F", "Nb Enf", "Nb Ded"}
	cells := []gridCell{}
	for _, h := range head {
		cells = append(cells, gridCell{text: h, align: "C", bold: true, fill: true})
	}
	w.gridRow(x, gridW, cells, 4.6, 5.8)
	values := []string{orText(e.CNSS, "Entrant"), shortDate(e.BirthDate), shortDate(e.HireDate), e.IdentityDocument(), orText(e.PaymentMethod, "Virement"), e.RIB,
		e.BankName, orText(e.ContractType, "CDI"), orText(e.MutuelleNumber, "0"), orText(e.CIMRNumber, "0"), gender, e.MaritalStatus,
		strconv.Itoa(e.ChildrenCount), strconv.Itoa(e.Dependants)}
	cells = cells[:0]
	for _, v := range values {
		cells = append(cells, gridCell{text: v, align: "C"})
	}
	w.gridRow(x, gridW, cells, 5, 7)
	w.y += 3
	// Rubric lines.
	lineW := []float64{11, 60, 17, 20, 12, 20, 20, 12, 18}
	scale = width / sum(lineW)
	for i := range lineW {
		lineW[i] *= scale
	}
	// Two-row header: spanning groups drawn manually.
	headY := w.y
	groupX := x + lineW[0] + lineW[1] + lineW[2] + lineW[3]
	w.gridRow(x, []float64{lineW[0], lineW[1], lineW[2], lineW[3]}, []gridCell{{text: "N°", align: "C", bold: true, fill: true},
		{text: "Désignation", align: "C", bold: true, fill: true}, {text: "Nombre", align: "C", bold: true, fill: true}, {text: "Base", align: "C", bold: true, fill: true}}, 9, 7)
	w.y = headY
	w.gridRow(groupX, []float64{lineW[4] + lineW[5] + lineW[6], lineW[7] + lineW[8]}, []gridCell{{text: "Part salariale", align: "C", bold: true, fill: true},
		{text: "Part patronale", align: "C", bold: true, fill: true}}, 4.5, 7)
	w.gridRow(groupX, lineW[4:], []gridCell{{text: "Taux", align: "C", bold: true, fill: true}, {text: "Gain", align: "C", bold: true, fill: true},
		{text: "Retenue", align: "C", bold: true, fill: true}, {text: "Taux", align: "C", bold: true, fill: true}, {text: "Retenue", align: "C", bold: true, fill: true}}, 4.5, 7)
	for _, l := range view.Lines {
		w.gridRow(x, lineW, []gridCell{{text: l.Code, align: "C", fill: l.Total}, {text: l.Label, bold: l.Total, fill: l.Total}, {text: l.Number, align: "R", fill: l.Total},
			{text: base3FR(l.Base), align: "R", fill: l.Total}, {text: l.Rate, align: "R", fill: l.Total}, {text: amountFR(l.Gain), align: "R", bold: l.Total, fill: l.Total},
			{text: amountFR(l.Deduction), align: "R", bold: l.Total, fill: l.Total}, {text: l.EmployerRate, align: "R", fill: l.Total},
			{text: amountFR(l.Employer), align: "R", bold: l.Total, fill: l.Total}}, 5, 7.5)
	}
	w.y += 3
	// Cumuls and net to pay.
	cumW := []float64{16, 21, 21, 21, 21, 20, 21, 16}
	netW := 33.0
	scale = (width - netW) / sum(cumW)
	for i := range cumW {
		cumW[i] *= scale
	}
	heads := []string{"Cumuls", "Salaire brut", "Net imposable", "Charges salariales", "Base CNSS", "Retenue IGR", "Déd. Charges Familiales", "Nbre jours travaillé"}
	cumY := w.y
	w.headRow(x, cumW, heads, 7.5, 6.5)
	for _, r := range view.Cumuls {
		zero := func(v int64) string {
			if v == 0 {
				return "0,00"
			}
			return amountFR(v)
		}
		w.gridRow(x, cumW, []gridCell{{text: r.Label, bold: true, fill: true}, {text: zero(r.Cumuls.Gross), align: "R"}, {text: zero(r.Cumuls.NetTaxable), align: "R"},
			{text: zero(r.Cumuls.EmployeeSocial), align: "R"}, {text: zero(r.Cumuls.CNSSBase), align: "R"}, {text: zero(r.Cumuls.IncomeTax), align: "R"},
			{text: zero(r.Cumuls.FamilyRelief), align: "R"}, {text: fixed2(r.Days), align: "R"}}, 5, 7.5)
	}
	netX := w.right - netW
	w.f.SetLineWidth(0.4)
	w.setDrawColor(colorNavy)
	w.setFillColor(colorHeadBg)
	w.f.Rect(netX, cumY, netW, 17.5, "FD")
	w.f.SetXY(netX, cumY+2.5)
	w.setFont(resolvedStyle{family: "Helvetica", size: 7.5, bold: true})
	w.setTextColor(colorNavy)
	w.f.CellFormat(netW, 4, w.text("NET À PAYER"), "", 2, "C", false, 0, "")
	w.f.SetX(netX)
	w.setFont(resolvedStyle{family: "Helvetica", size: 11, bold: true})
	net := amountFR(view.NetPay)
	if net == "" {
		net = "0,00"
	}
	w.f.CellFormat(netW, 7, w.text(net+" MAD"), "", 2, "C", false, 0, "")
	w.setTextColor(colorInk)
	w.y = cumY + 19.5
	// Legal mention.
	if view.Note != "" {
		w.setFont(resolvedStyle{family: "Helvetica", size: 7.5, bold: true})
		w.f.SetXY(x, w.y)
		w.f.MultiCell(width, 3.6, w.text(view.Note), "", "L", false)
		w.y = w.f.GetY() + 1
	}
	mention := PayslipFooter
	w.setFont(resolvedStyle{family: "Helvetica", size: 7, italic: true})
	w.setTextColor(colorMuted)
	w.f.SetXY(x, w.y)
	w.f.MultiCell(width, 3.4, w.text(mention), "", "C", false)
	if w.showHeader && !w.letterhead.HideFooter && w.frames == nil {
		w.f.SetXY(x, w.f.GetY()+1)
		w.f.MultiCell(width, 3.4, w.text(FooterLine(w.company, w.letterhead)), "", "C", false)
	}
	w.setTextColor(colorInk)
}

func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

func orDash(v string) string { return orText(v, "—") }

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
