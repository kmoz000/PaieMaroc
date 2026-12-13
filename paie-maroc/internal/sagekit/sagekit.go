// Package sagekit builds the Sage 100 Comptabilité i7 import kit of a closed
// payroll month: the OD file produced by the same path as the « Exports & Sage
// 100 » screen (period employees → payroll.CalculateBatch → exporter.Generate
// with the company's Sage settings), the Livre de paie (PDF and CSV), the annual
// summary, the chart of accounts to create in Sage and the control totals, and
// it checks the OD with the independent sagecheck reader.
package sagekit

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagecheck"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// AccountLabels are the CGNC labels of the accounts used by the payroll OD
// (default Sage configuration), as they should be created in Sage.
var AccountLabels = map[string]string{
	"617100": "Rémunérations du personnel",
	"617400": "Charges sociales",
	"343100": "Avances et acomptes au personnel",
	"443200": "Rémunérations dues au personnel",
	"444100": "Caisse nationale de sécurité sociale",
	"444300": "Caisses de retraite (CIMR)",
	"444500": "Assurance maladie obligatoire (AMO)",
	"444800": "Mutuelles",
	"445250": "État, IR retenu à la source",
	"448700": "Créditeurs divers, retenues salaires",
}

// Kit is what Build produced.
type Kit struct {
	Period     string
	Files      []string // file names written in the output directory
	Batch      payroll.BatchResult
	Advances   int64
	OD         exporter.File
	Report     sagecheck.Report
	Accounts   []string // accounts of the chart, after the Sage account length
	Sections   []string
	Config     exporter.SageConfig
	AnnualRows []store.AnnualRow
}

// Build writes the kit of period (AAAA-MM) into dir.
func Build(ctx context.Context, db *store.Store, period, dir string) (Kit, error) {
	kit := Kit{Period: period}
	settings, err := db.GetCompanySettings(ctx)
	if err != nil {
		return kit, err
	}
	kit.Config = settings.Sage
	employees := []payroll.Employee{}
	if err := db.WalkPeriodEmployees(ctx, period, func(e payroll.Employee) error {
		employees = append(employees, e)
		return nil
	}); err != nil {
		return kit, err
	}
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) > 0 {
		return kit, fmt.Errorf("%s (%s): %s", issues[0].EmployeeID, issues[0].Field, issues[0].Message)
	}
	kit.Batch = batch
	for _, row := range batch.Rows {
		kit.Advances += row.Employee.AdvanceCentimes
	}
	request := exporter.Request{
		Format:      exporter.FormatSage100,
		Company:     exporter.Company{Name: settings.Name, AffiliateCNSS: settings.AffiliateCNSS, RIB: settings.RIB, Participant: settings.Participant},
		Payroll:     batch,
		Period:      period,
		ExecutionAt: exporter.PeriodEndDate(period, time.Time{}),
		BatchNumber: 1,
		Sage:        settings.Sage,
	}
	od, err := exporter.Generate(request)
	if err != nil {
		return kit, err
	}
	kit.OD = od
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return kit, err
	}
	write := func(name string, content []byte) error {
		kit.Files = append(kit.Files, name)
		return os.WriteFile(filepath.Join(dir, name), content, 0o644)
	}
	if err := write(od.Name, od.Content); err != nil {
		return kit, err
	}

	request.Format = exporter.FormatLivrePaie
	livreCSV, err := exporter.Generate(request)
	if err != nil {
		return kit, err
	}
	if err := write(livreCSV.Name, livreCSV.Content); err != nil {
		return kit, err
	}
	letterhead, err := db.GetLetterhead(ctx)
	if err != nil {
		return kit, err
	}
	pdf, err := hrdocs.RenderLivrePDF(hrdocs.Company{Name: settings.Name, Address: settings.Address, City: settings.City,
		ICE: settings.ICE, IF: settings.IF, RC: settings.RC, Patente: settings.Patente, AffiliateCNSS: settings.AffiliateCNSS},
		letterhead, period, batch.RulesVersion, batch.Rows)
	if err != nil {
		return kit, err
	}
	if err := write(hrdocs.SafeFileName("Livre_de_paie_"+period)+".pdf", pdf.Data); err != nil {
		return kit, err
	}

	year := period[:4]
	kit.AnnualRows, err = db.AnnualSummary(ctx, year)
	if err != nil {
		return kit, err
	}
	if err := write("ETAT_ANNUEL_SALAIRES_"+year+".csv", annualCSV(kit.AnnualRows)); err != nil {
		return kit, err
	}

	// Chart of accounts and sections the import needs.
	config := settings.Sage
	accountLength := config.AccountLength
	pad := func(account string) string {
		if accountLength > 0 && len(account) < accountLength {
			return account + strings.Repeat("0", accountLength-len(account))
		}
		return account
	}
	chart := map[string]bool{}
	var plan bytes.Buffer
	plan.WriteString("Compte;Intitule\r\n")
	codes := make([]string, 0, len(AccountLabels))
	for code := range AccountLabels {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		account := pad(code)
		chart[account] = true
		kit.Accounts = append(kit.Accounts, account)
		fmt.Fprintf(&plan, "%s;%s\r\n", account, AccountLabels[code])
	}
	if err := write("PLAN_COMPTABLE_PAIE.csv", encodeANSI(plan.Bytes())); err != nil {
		return kit, err
	}
	sections := map[string]bool{}
	for _, row := range batch.Rows {
		site := strings.TrimSpace(row.Employee.SiteID)
		if site == "" {
			site = "SIEGE"
		}
		if !sections[site] {
			sections[site] = true
			kit.Sections = append(kit.Sections, site)
		}
	}
	sort.Strings(kit.Sections)

	kit.Report = sagecheck.Check(od.Content, sagecheck.Options{
		Period: period, Journal: config.JournalCode, Accounts: chart, Sections: sections,
		DecimalComma: config.DecimalComma, HasHeader: config.IncludeHeader,
	})
	if err := write("TOTAUX_CONTROLE_"+strings.ReplaceAll(period, "-", "")+".csv", encodeANSI(controlCSV(kit))); err != nil {
		return kit, err
	}
	return kit, nil
}

func encodeANSI(content []byte) []byte {
	out, err := charmap.Windows1252.NewEncoder().Bytes(content)
	if err != nil {
		return content
	}
	return out
}

// MAD formats centimes as « 1234,56 » (decimal comma, no thousands separator).
func MAD(centimes int64) string {
	sign := ""
	if centimes < 0 {
		sign, centimes = "-", -centimes
	}
	return fmt.Sprintf("%s%d,%02d", sign, centimes/100, centimes%100)
}

func controlCSV(kit Kit) []byte {
	var buf bytes.Buffer
	buf.WriteString("Rubrique;Compte;Intitule;Debit;Credit\r\n")
	for _, account := range kit.Accounts {
		t := kit.Report.Accounts[account]
		code := account
		if len(code) > 6 {
			code = code[:6]
		}
		fmt.Fprintf(&buf, "Compte;%s;%s;%s;%s\r\n", account, AccountLabels[code], MAD(t.Debit), MAD(t.Credit))
	}
	fmt.Fprintf(&buf, "Total;;Journal %s;%s;%s\r\n", kit.Config.JournalCode, MAD(kit.Report.Total.Debit), MAD(kit.Report.Total.Credit))
	for _, section := range kit.Sections {
		t := kit.Report.Sections[section]
		fmt.Fprintf(&buf, "Section;%s;Site %s;%s;%s\r\n", section, section, MAD(t.Debit), MAD(t.Credit))
	}
	b := kit.Batch
	fmt.Fprintf(&buf, "Paie;;Salariés payés;%d;\r\n", len(b.Rows))
	fmt.Fprintf(&buf, "Paie;;Masse salariale brute;%s;\r\n", MAD(b.GrossTotalCentimes))
	fmt.Fprintf(&buf, "Paie;;Charges patronales;%s;\r\n", MAD(b.EmployerChargesTotal))
	fmt.Fprintf(&buf, "Paie;;Cotisations salariales;%s;\r\n", MAD(b.EmployeeSocialTotal))
	fmt.Fprintf(&buf, "Paie;;IR retenu;%s;\r\n", MAD(b.IncomeTaxTotal))
	fmt.Fprintf(&buf, "Paie;;Avances récupérées;%s;\r\n", MAD(kit.Advances))
	fmt.Fprintf(&buf, "Paie;;Net à payer;%s;\r\n", MAD(b.NetTotalCentimes))
	fmt.Fprintf(&buf, "Paie;;Coût employeur;%s;\r\n", MAD(b.EmployerCostCentimes))
	return buf.Bytes()
}

func annualCSV(rows []store.AnnualRow) []byte {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM for Excel
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	_ = w.Write([]string{"Matricule", "Nom", "Prénom", "CIN", "CNSS", "Mois payés", "Jours", "Brut", "Exonéré",
		"Frais professionnels", "Cotisations salariales", "Net imposable", "IR", "Net payé", "Charges patronales"})
	for _, r := range rows {
		_ = w.Write([]string{r.EmployeeID, r.LastName, r.FirstName, r.CIN, r.CNSS, fmt.Sprint(r.Months), fmt.Sprint(r.DaysWorked),
			MAD(r.Gross), MAD(r.Exempt), MAD(r.ProfessionalExpense), MAD(r.EmployeeSocial), MAD(r.NetTaxable),
			MAD(r.IncomeTax), MAD(r.NetPay), MAD(r.EmployerCharges)})
	}
	w.Flush()
	return buf.Bytes()
}

// MonthTotals are the payroll control totals of one closed month.
type MonthTotals struct {
	Period                                 string
	Headcount                              int
	Gross, EmployerCharges, EmployeeSocial int64
	IncomeTax, Advances, OtherDeductions   int64
	Net, EmployerCost                      int64
}

// YearTotals computes the control totals of every closed month of year and
// writes them to dir as SIMULATION_<year>_MENSUEL.csv (dir "" = no file).
func YearTotals(ctx context.Context, db *store.Store, year, dir string) ([]MonthTotals, error) {
	periods, err := db.ListPeriods(ctx)
	if err != nil {
		return nil, err
	}
	out := []MonthTotals{}
	for i := len(periods) - 1; i >= 0; i-- {
		p := periods[i]
		if !strings.HasPrefix(p.Period, year+"-") || p.Status != store.PeriodClosed {
			continue
		}
		employees := []payroll.Employee{}
		if err := db.WalkPeriodEmployees(ctx, p.Period, func(e payroll.Employee) error {
			employees = append(employees, e)
			return nil
		}); err != nil {
			return nil, err
		}
		batch, issues := payroll.CalculateBatch(employees)
		if len(issues) > 0 {
			return nil, fmt.Errorf("%s %s: %s", p.Period, issues[0].EmployeeID, issues[0].Message)
		}
		t := MonthTotals{Period: p.Period, Headcount: len(batch.Rows), Gross: batch.GrossTotalCentimes,
			EmployerCharges: batch.EmployerChargesTotal, EmployeeSocial: batch.EmployeeSocialTotal,
			IncomeTax: batch.IncomeTaxTotal, Net: batch.NetTotalCentimes, EmployerCost: batch.EmployerCostCentimes}
		for _, row := range batch.Rows {
			t.Advances += row.Employee.AdvanceCentimes
			t.OtherDeductions += row.OtherDeductions
		}
		out = append(out, t)
	}
	if dir == "" {
		return out, nil
	}
	var buf bytes.Buffer
	buf.WriteString("Mois;Effectif paye;Brut;Charges patronales;Cotisations salariales;IR;Avances;Autres retenues;Net a payer;Cout employeur\r\n")
	var total MonthTotals
	for _, t := range out {
		fmt.Fprintf(&buf, "%s;%d;%s;%s;%s;%s;%s;%s;%s;%s\r\n", t.Period, t.Headcount, MAD(t.Gross), MAD(t.EmployerCharges),
			MAD(t.EmployeeSocial), MAD(t.IncomeTax), MAD(t.Advances), MAD(t.OtherDeductions), MAD(t.Net), MAD(t.EmployerCost))
		total.Gross += t.Gross
		total.EmployerCharges += t.EmployerCharges
		total.EmployeeSocial += t.EmployeeSocial
		total.IncomeTax += t.IncomeTax
		total.Advances += t.Advances
		total.OtherDeductions += t.OtherDeductions
		total.Net += t.Net
		total.EmployerCost += t.EmployerCost
	}
	fmt.Fprintf(&buf, "Total %s;;%s;%s;%s;%s;%s;%s;%s;%s\r\n", year, MAD(total.Gross), MAD(total.EmployerCharges),
		MAD(total.EmployeeSocial), MAD(total.IncomeTax), MAD(total.Advances), MAD(total.OtherDeductions), MAD(total.Net), MAD(total.EmployerCost))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return out, os.WriteFile(filepath.Join(dir, "SIMULATION_"+year+"_MENSUEL.csv"), buf.Bytes(), 0o644)
}
