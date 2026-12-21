package exporter_test

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
)

// The configuration kit follows the current mapping: changed accounts, tiers,
// account length, an account shared by two roles, and the encodings (chart in
// ANSI / CRLF / « ; », guide in UTF-8 with BOM).
func TestSageConfigKit(t *testing.T) {
	t.Parallel()
	config := exporter.SageConfig{
		AccountLength: 8,
		DecimalComma:  true,
		Gross:         exporter.SageAccount{Account: "617110"},
		CNSS:          exporter.SageAccount{Account: "444100", Tiers: "CNSS01"},
		AMO:           exporter.SageAccount{Account: "444100"}, // shared with CNSS
	}
	chart := exporter.SageChartCSV(config)
	text, err := charmap.Windows1252.NewDecoder().Bytes(chart)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(chart, []byte{0xC9, 't', 'a', 't'}) { // « État » in Windows-1252
		t.Fatalf("chart is not ANSI: %q", chart)
	}
	lines := strings.Split(strings.TrimSuffix(string(text), "\r\n"), "\r\n")
	if lines[0] != "Compte;Intitule;Sens;Compte tiers" {
		t.Fatalf("header %q", lines[0])
	}
	want := map[string]string{
		"61711000": "61711000;Rémunérations du personnel;D;",
		"61740000": "61740000;Charges sociales;D;",
		"44410000": "44410000;Caisse nationale de sécurité sociale / Assurance maladie obligatoire (AMO);C;CNSS01",
		"44320000": "44320000;Rémunérations dues au personnel;C;",
		"44525000": "44525000;État, IR retenu à la source;C;",
	}
	seen := map[string]bool{}
	for _, line := range lines[1:] {
		account := strings.SplitN(line, ";", 2)[0]
		if seen[account] {
			t.Fatalf("account %s listed twice", account)
		}
		seen[account] = true
		if w, ok := want[account]; ok && line != w {
			t.Errorf("line %q, want %q", line, w)
		}
	}
	if len(lines) != 1+10 || seen["61710000"] {
		t.Fatalf("chart lines %q", lines)
	}

	// Net per employee: the net account names the employee as tiers.
	config.NetPerEmployee = true
	if !strings.Contains(string(exporter.SageChartCSV(config)), "44320000;R\xe9mun\xe9rations dues au personnel;C;matricule du salari\xe9") {
		t.Fatalf("net per employee tiers missing: %q", exporter.SageChartCSV(config))
	}

	guide := exporter.SageFormatGuide(config)
	if !bytes.HasPrefix(guide, []byte("\xEF\xBB\xBF")) || !strings.Contains(string(guide), "\r\n") {
		t.Fatal("guide must be UTF-8 with BOM and CRLF")
	}
	for _, fragment := range []string{"Délimité", "point-virgule ;", "ANSI / Windows-1252", "JJMMAA", "virgule (1234,56)",
		"Code journal ........... OD", "8 caractères", "61711000", "Montant crédit (option B)", "(à vérifier)"} {
		if !strings.Contains(string(guide), fragment) {
			t.Errorf("guide misses %q", fragment)
		}
	}
	if strings.Contains(string(guide), "▸") {
		t.Error("guide uses a character outside Windows-1252 menus")
	}

	archive, err := exporter.SageConfigKit(config, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 2 || reader.File[0].Name != exporter.SageKitChartName || reader.File[1].Name != exporter.SageKitGuideName {
		t.Fatalf("kit entries %v", reader.File)
	}
	f, _ := reader.File[0].Open()
	content, _ := io.ReadAll(f)
	if !bytes.Equal(content, exporter.SageChartCSV(config)) {
		t.Fatal("zipped chart differs")
	}
}
