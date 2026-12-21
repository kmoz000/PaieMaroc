package exporter_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

const demoPeriod = "2026-10"

func demoBatch(t *testing.T, n int) payroll.BatchResult {
	t.Helper()
	batch, issues := payroll.CalculateBatch(demo.ForPeriod(demo.Employees(n), demoPeriod))
	if len(issues) != 0 {
		t.Fatalf("demo batch issues: %+v", issues[0])
	}
	return batch
}

func demoRequest(t *testing.T, format exporter.Format, n int) exporter.Request {
	c := demo.Company()
	return exporter.Request{
		Format:      format,
		Company:     exporter.Company{Name: c.Name, AffiliateCNSS: c.AffiliateCNSS, RIB: c.RIB, Participant: c.Participant},
		Payroll:     demoBatch(t, n),
		Period:      demoPeriod,
		ExecutionAt: time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC),
		BatchNumber: 3,
	}
}

func sumNet(batch payroll.BatchResult) int64 {
	var total int64
	for _, row := range batch.Rows {
		total += row.NetPay
	}
	return total
}

func ibanValid(iban string) bool {
	if len(iban) != 28 || !strings.HasPrefix(iban, "MA") {
		return false
	}
	rearranged := iban[4:] + "2210" + iban[2:4]
	n, ok := new(big.Int).SetString(rearranged, 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

func TestRIBKeyAndIBAN(t *testing.T) {
	t.Parallel()
	rib := demo.RIB("007", "780", 1234567890123)
	if !exporter.ValidRIB(rib) {
		t.Fatalf("generated RIB %s invalid", rib)
	}
	tampered := rib[:23] + string('0'+(rib[23]-'0'+1)%10)
	if exporter.ValidRIB(tampered) {
		t.Fatalf("tampered RIB %s accepted", tampered)
	}
	iban, err := exporter.MoroccanIBAN(rib)
	if err != nil || !ibanValid(iban) {
		t.Fatalf("IBAN %s invalid (%v)", iban, err)
	}
}

func TestDemoSIMT500Contract(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatSIMT500, 40)
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(file.Content), "\r\n"), "\r\n")
	if len(lines) != 42 {
		t.Fatalf("lines = %d, want header + 40 + footer", len(lines))
	}
	var total int64
	for i, line := range lines {
		if len(line) != 500 {
			t.Fatalf("line %d length %d", i+1, len(line))
		}
		for _, c := range line {
			if c < 32 || c > 126 {
				t.Fatalf("line %d contains non-ASCII %q", i+1, c)
			}
		}
		if i > 0 && i < 41 {
			if line[:2] != "04" {
				t.Fatalf("detail %d type %q", i, line[:2])
			}
			amount, _ := strconv.ParseInt(line[47:63], 10, 64)
			total += amount
		}
	}
	if total != sumNet(request.Payroll) {
		t.Fatalf("detail total %d != net %d", total, sumNet(request.Payroll))
	}
	footer := lines[41]
	if footer[:2] != "11" || footer[2:7] != "00040" {
		t.Fatalf("footer = %q", footer[:27])
	}
	if got, _ := strconv.ParseInt(footer[7:27], 10, 64); got != total {
		t.Fatalf("footer total %d != %d", got, total)
	}
}

func TestDemoBankExportsSkipWrongRIBKey(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatISO20022} {
		request := demoRequest(t, format, 3)
		rib := request.Payroll.Rows[1].Employee.RIB
		request.Payroll.Rows[1].Employee.RIB = rib[:22] + "00"
		if exporter.ValidRIB(request.Payroll.Rows[1].Employee.RIB) {
			continue // key happened to be 00
		}
		bad := request.Payroll.Rows[1].Employee
		file, err := exporter.Generate(request)
		if err != nil {
			t.Fatalf("%s: one wrong RIB key blocked the file: %v", format, err)
		}
		if file.RecordCount != 2 || strings.Contains(string(file.Content), bad.RIB) {
			t.Errorf("%s: the wrong-key RIB reached the file (records=%d)", format, file.RecordCount)
		}
		if len(file.Warnings) != 1 || file.Warnings[0].EmployeeID != bad.ID || !strings.Contains(file.Warnings[0].Message, "clé RIB") {
			t.Errorf("%s: warnings = %+v", format, file.Warnings)
		}
	}
}

type isoDoc struct {
	GrpHdr struct {
		MsgID   string `xml:"MsgId"`
		NbOfTxs int    `xml:"NbOfTxs"`
		CtrlSum string `xml:"CtrlSum"`
	} `xml:"CstmrCdtTrfInitn>GrpHdr"`
	PmtInf struct {
		NbOfTxs  int    `xml:"NbOfTxs"`
		CtrlSum  string `xml:"CtrlSum"`
		DbtrIBAN string `xml:"DbtrAcct>Id>IBAN"`
		DbtrAgt  string `xml:"DbtrAgt>FinInstnId>Othr>Id"`
		ChrgBr   string `xml:"ChrgBr"`
		Tx       []struct {
			E2E    string `xml:"PmtId>EndToEndId"`
			Amount struct {
				Ccy   string `xml:"Ccy,attr"`
				Value string `xml:",chardata"`
			} `xml:"Amt>InstdAmt"`
			CdtrAgt string `xml:"CdtrAgt>FinInstnId>Othr>Id"`
			Name    string `xml:"Cdtr>Nm"`
			IBAN    string `xml:"CdtrAcct>Id>IBAN"`
		} `xml:"CdtTrfTxInf"`
	} `xml:"CstmrCdtTrfInitn>PmtInf"`
}

func centsOf(t *testing.T, value string) int64 {
	t.Helper()
	parts := strings.SplitN(value, ".", 2)
	if len(parts) != 2 || len(parts[1]) != 2 {
		t.Fatalf("amount %q must have 2 decimals with a dot", value)
	}
	whole, _ := strconv.ParseInt(parts[0], 10, 64)
	frac, _ := strconv.ParseInt(parts[1], 10, 64)
	return whole*100 + frac
}

func TestDemoISO20022Structure(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatISO20022, 40)
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	var doc isoDoc
	if err := xml.Unmarshal(file.Content, &doc); err != nil {
		t.Fatalf("XML: %v", err)
	}
	if !bytes.Contains(file.Content, []byte(`xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.03"`)) {
		t.Fatal("missing pain.001.001.03 namespace")
	}
	net := sumNet(request.Payroll)
	if doc.GrpHdr.NbOfTxs != 40 || doc.PmtInf.NbOfTxs != 40 || len(doc.PmtInf.Tx) != 40 {
		t.Fatalf("transaction counts = %d/%d/%d", doc.GrpHdr.NbOfTxs, doc.PmtInf.NbOfTxs, len(doc.PmtInf.Tx))
	}
	if centsOf(t, doc.GrpHdr.CtrlSum) != net || centsOf(t, doc.PmtInf.CtrlSum) != net {
		t.Fatalf("control sums %s/%s != %d", doc.GrpHdr.CtrlSum, doc.PmtInf.CtrlSum, net)
	}
	if !ibanValid(doc.PmtInf.DbtrIBAN) || doc.PmtInf.DbtrAgt != "007" || doc.PmtInf.ChrgBr != "SLEV" {
		t.Fatalf("debtor = %s / %s / %s", doc.PmtInf.DbtrIBAN, doc.PmtInf.DbtrAgt, doc.PmtInf.ChrgBr)
	}
	if len(doc.GrpHdr.MsgID) > 35 {
		t.Fatalf("MsgId longer than 35: %q", doc.GrpHdr.MsgID)
	}
	seen := map[string]bool{}
	var sum int64
	for _, tx := range doc.PmtInf.Tx {
		if tx.Amount.Ccy != "MAD" || !ibanValid(tx.IBAN) || len(tx.CdtrAgt) != 3 || tx.Name == "" {
			t.Fatalf("bad transfer %+v", tx)
		}
		if seen[tx.E2E] {
			t.Fatalf("duplicate EndToEndId %s", tx.E2E)
		}
		seen[tx.E2E] = true
		sum += centsOf(t, tx.Amount.Value)
	}
	if sum != net {
		t.Fatalf("transfers sum %d != %d", sum, net)
	}
}

func readSemicolon(t *testing.T, content []byte) [][]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})))
	r.Comma = ';'
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestDemoCSVAndCNSSControl(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatCSV, 40)
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(file.Content, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("CSV must start with a UTF-8 BOM for Excel")
	}
	if records := readSemicolon(t, file.Content); len(records) != 41 {
		t.Fatalf("CSV rows = %d, want header + 40", len(records))
	}

	request.Format = exporter.FormatCNSSControl
	file, err = exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	records := readSemicolon(t, file.Content)
	if len(records) != 41 || records[0][7] != "SALAIRE_BRUT_MAD" {
		t.Fatalf("CNSS control header/rows = %v / %d", records[0], len(records))
	}
	for i, row := range request.Payroll.Rows {
		declared := centsOf(t, records[i+1][7])
		if declared != row.TaxableGross {
			t.Fatalf("%s declared %d, want CNSS-liable %d (exempt indemnities excluded)", row.Employee.ID, declared, row.TaxableGross)
		}
		if records[i+1][0] != "6389408" || records[i+1][1] != demoPeriod {
			t.Fatalf("affilié/période = %v", records[i+1][:2])
		}
	}
}

func TestDemoSage100BalancedPerSiteAndEncoding(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatSage100, 40)
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := charmap.Windows1252.NewDecoder().Bytes(file.Content)
	if err != nil {
		t.Fatal(err)
	}
	records := readSemicolon(t, decoded)
	bySite := map[string][2]int64{}
	for _, row := range records {
		if row[1] != "311026" {
			t.Fatalf("date %q, want period end 311026", row[1])
		}
		pair := bySite[row[5]]
		pair[0] += parseSageAmount(t, row[9])
		pair[1] += parseSageAmount(t, row[10])
		bySite[row[5]] = pair
	}
	if len(bySite) != len(demo.Sites) {
		t.Fatalf("sections = %v, want one per site", bySite)
	}
	for site, pair := range bySite {
		if pair[0] != pair[1] {
			t.Fatalf("site %s unbalanced: D %d C %d", site, pair[0], pair[1])
		}
	}
	var gross, cost int64
	for _, row := range request.Payroll.Rows {
		gross += row.Employee.GrossCentimes
		cost += row.EmployerCost
	}
	if file.TotalCentimes != cost {
		t.Fatalf("total debit %d, want employer cost %d (gross %d + charges)", file.TotalCentimes, cost, gross)
	}
}

func TestDemoLivreTotalsMatchBatch(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatLivrePaie, 12)
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatal(err)
	}
	records := readSemicolon(t, file.Content)
	byLabel := map[string][]string{}
	for _, row := range records {
		if len(row) > 1 {
			byLabel[row[1]] = row
		}
	}
	parse := func(value string) int64 {
		f, _ := strconv.ParseFloat(strings.Replace(value, ",", ".", 1), 64)
		return int64(f*100 + 0.5*sign(f))
	}
	check := func(label string, want int64) {
		row := byLabel[label]
		if row == nil {
			t.Fatalf("missing line %q", label)
		}
		if got := parse(row[len(row)-1]); got != want {
			t.Fatalf("%s total = %d, want %d", label, got, want)
		}
	}
	var gross, net, ir, cost int64
	for _, row := range request.Payroll.Rows {
		gross += row.Employee.GrossCentimes
		net += row.NetPay
		ir += row.IncomeTax
		cost += row.EmployerCost
	}
	check("Total Brut", gross)
	check("Net à payer", net)
	check("Prélèvement IGR", ir)
	check("Coût total", cost)
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

func TestDemoStreamsMatchGenerate(t *testing.T) {
	t.Parallel()
	request := demoRequest(t, exporter.FormatSIMT500, 25)
	walk := func(ctx context.Context, yield func(payroll.Result) error) error {
		for _, row := range request.Payroll.Rows {
			if err := yield(row); err != nil {
				return err
			}
		}
		return nil
	}
	var buf bytes.Buffer
	result, err := exporter.Stream(context.Background(), exporter.StreamRequest{
		Format: exporter.FormatSIMT500, Company: request.Company, Period: demoPeriod,
		ExecutionAt: request.ExecutionAt, BatchNumber: 3,
	}, walk, &buf)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if result.RecordCount != 25 || result.TotalCentimes != sumNet(request.Payroll) {
		t.Fatalf("stream result = %+v", result)
	}
	archive, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(archive.File) != 1 {
		t.Fatalf("zip = %v / %v", err, archive)
	}
}
