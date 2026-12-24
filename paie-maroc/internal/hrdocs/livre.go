package hrdocs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// LivreColumn is one rubric of the monthly Livre de paie (Code du travail, art. 370).
type LivreColumn struct {
	Title string
	Value func(row payroll.Result) int64
	Days  bool // value is in hundredths of a day, printed "26,00"
}

// LivreColumns lists the rubrics in the order of the on-screen Livre de paie.
func LivreColumns() []LivreColumn {
	return []LivreColumn{
		{Title: "Jours", Days: true, Value: func(r payroll.Result) int64 { return int64(r.Employee.DaysWorkedHalves()) * 50 }},
		{Title: "Salaire base", Value: func(r payroll.Result) int64 { return r.Employee.GrossCentimes - r.Employee.ExemptCentimes }},
		{Title: "Exonéré", Value: func(r payroll.Result) int64 { return r.Employee.ExemptCentimes }},
		{Title: "Total brut", Value: func(r payroll.Result) int64 { return r.Employee.GrossCentimes }},
		{Title: "CNSS", Value: func(r payroll.Result) int64 { return r.EmployeeCNSS }},
		{Title: "AMO", Value: func(r payroll.Result) int64 { return r.EmployeeAMO }},
		{Title: "Frais pro.", Value: func(r payroll.Result) int64 { return r.ProfessionalExpense }},
		{Title: "IR", Value: func(r payroll.Result) int64 { return r.IncomeTax }},
		{Title: "Avances", Value: func(r payroll.Result) int64 { return r.Employee.AdvanceCentimes }},
		{Title: "Net à payer", Value: func(r payroll.Result) int64 { return r.NetPay }},
		{Title: "Ch. patronales", Value: func(r payroll.Result) int64 { return r.EmployerCost - r.Employee.GrossCentimes }},
		{Title: "Coût empl.", Value: func(r payroll.Result) int64 { return r.EmployerCost }},
	}
}

func daysText(hundredths int64) string {
	return strings.Replace(strconv.FormatFloat(float64(hundredths)/100, 'f', 2, 64), ".", ",", 1)
}

// RenderLivrePDF renders the monthly Livre de paie on landscape A4 pages: one
// line per employee, the rubric header repeated on every page and a totals line
// at the end. Like the built-in payslip it prints no letterhead (no designed
// header or footer, no logo): the company identity line heads every page.
func RenderLivrePDF(company Company, period, rulesVersion string, rows []payroll.Result) (PDF, error) {
	month, err := time.Parse("2006-01", period)
	if err != nil {
		return PDF{}, fmt.Errorf("période invalide: %q", period)
	}
	if len(rows) == 0 {
		return PDF{}, errors.New("aucun salarié dans cette période")
	}
	page := PageSetup{MarginTop: 10, MarginRight: 8, MarginBottom: 14, MarginLeft: 8, Landscape: true, FontFamily: "Arial", FontSize: 7}
	// No letterhead: only "Page n / N" in the footer when the month spans pages.
	w := newWriter(page, company, Letterhead{}, false, false)
	columns := LivreColumns()
	const rowH, headH, size = 5.0, 7.0, 6.8
	idW, nameW := 16.0, 42.0
	numW := (w.right - w.left - idW - nameW) / float64(len(columns))
	widths := []float64{idW, nameW}
	for range columns {
		widths = append(widths, numW)
	}
	title := fmt.Sprintf("Livre de paie %s %d", strings.ToLower(frenchMonths[month.Month()-1]), month.Year())

	heading := func() {
		w.setTextColor(colorInk)
		w.f.SetXY(w.left, w.y)
		w.setFont(resolvedStyle{family: "Helvetica", size: 11, bold: true})
		name := w.company.Name
		if name == "" {
			name = "Raison sociale à renseigner"
		}
		w.f.CellFormat(w.right-w.left, 5, w.text(name), "", 0, "LM", false, 0, "")
		w.f.SetXY(w.left, w.y)
		w.f.CellFormat(w.right-w.left, 5, w.text("LIVRE DE PAIE · "+strings.ToUpper(frenchMonths[month.Month()-1])+" "+strconv.Itoa(month.Year())), "", 0, "RM", false, 0, "")
		w.y += 5.5
		w.setTextColor(colorMuted)
		w.setFont(resolvedStyle{family: "Helvetica", size: 7.5})
		w.f.SetXY(w.left, w.y)
		meta := []string{}
		if w.company.AffiliateCNSS != "" {
			meta = append(meta, "N° CNSS : "+w.company.AffiliateCNSS)
		}
		if w.company.ICE != "" {
			meta = append(meta, "ICE : "+w.company.ICE)
		}
		meta = append(meta, "Code du travail art. 370", "Barème "+rulesVersion, "Montants en MAD")
		w.f.CellFormat(w.right-w.left, 4, w.text(strings.Join(meta, " · ")), "", 0, "LM", false, 0, "")
		w.y += 6
		w.setTextColor(colorInk)
		head := []gridCell{{text: "Matricule", fill: true, bold: true, align: "C"}, {text: "Nom et prénom", fill: true, bold: true}}
		for _, c := range columns {
			head = append(head, gridCell{text: c.Title, fill: true, bold: true, align: "C"})
		}
		w.gridRow(w.left, widths, head, headH, size)
	}

	totals := make([]int64, len(columns))
	for i, row := range rows {
		if i == 0 || w.y+rowH > w.bottom-rowH {
			w.newPage()
			heading()
		}
		e := row.Employee
		cells := []gridCell{{text: e.ID, align: "C"}, {text: strings.TrimSpace(strings.ToUpper(e.LastName) + " " + e.FirstName)}}
		for c, column := range columns {
			value := column.Value(row)
			totals[c] += value
			text := amountFR(value)
			if column.Days {
				text = daysText(value)
			}
			cells = append(cells, gridCell{text: text, align: "R", bold: column.Title == "Net à payer"})
		}
		w.gridRow(w.left, widths, cells, rowH, size)
	}
	if w.y+rowH > w.bottom {
		w.newPage()
		heading()
	}
	cells := []gridCell{{text: "TOTAL", fill: true, bold: true, align: "C"}, {text: fmt.Sprintf("%d salarié(s)", len(rows)), fill: true, bold: true}}
	for c, column := range columns {
		text := amountFR(totals[c])
		if column.Days {
			text = daysText(totals[c])
		}
		cells = append(cells, gridCell{text: text, align: "R", bold: true, fill: true})
	}
	w.gridRow(w.left, widths, cells, rowH+0.5, size)
	return w.output(title)
}
