package cnss_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
)

// A préétabli employee the payroll cannot declare (absent from the payroll,
// or refused) is written with the situation chosen for it, 0 jour / 0
// salaire: the file then has one B02 per A02, B03 equals A03 field for field,
// and it re-reads valid. Without a code (or with an unknown one) the line is
// left out and counted as missing (Damancom warning).
func TestGenerateWithChosenSituationsIsComplete(t *testing.T) {
	t.Parallel()
	pre := twoEmployeePreEstablished()
	var a03 string
	for _, line := range strings.Split(pre, "\n") {
		if strings.HasPrefix(line, "A03") {
			a03 = line
		}
	}
	source := memorySource{existing: map[string]cnss.Declaration{
		// AMINE refused by the e-BDS rules (30 days); SARA absent from the payroll.
		"168764720": {EmployeeID: "EMP-001", Days: 30, GrossCentimes: 800_000, CappedGrossCentimes: 600_000},
	}}
	for _, test := range []struct {
		name       string
		situations map[string]string
		b02        int
		missing    int
	}{
		{"no code", nil, 0, 2},
		{"unknown code", map[string]string{"170000001": "XX", "168764720": ""}, 0, 2},
		{"one code", map[string]string{"170000001": "SO"}, 1, 1},
		{"both codes", map[string]string{"170000001": "SO", "168764720": "CS"}, 2, 0},
	} {
		source.entrants = nil
		var output bytes.Buffer
		totals, err := cnss.GenerateWithSituations(strings.NewReader(pre), &output, source, "202610", test.situations)
		if test.b02 == 0 {
			// Nobody declarable: no file, but both lines are offered a code.
			if err == nil || totals.MissingPreEstablished != 2 || len(totals.PreEstablished) != 2 {
				t.Fatalf("%s: err %v, totals %+v", test.name, err, totals)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		records := checkBDS(t, output.String())
		if len(records["B02"]) != test.b02 || totals.MissingPreEstablished != test.missing || len(totals.PreEstablished) != 2 {
			t.Fatalf("%s: B02 %d, totals %+v", test.name, len(records["B02"]), totals)
		}
		for _, line := range totals.PreEstablished {
			if want := test.situations[line.CNSS]; line.Situation != want {
				t.Fatalf("%s: %s situation %q, want %q", test.name, line.CNSS, line.Situation, want)
			}
		}
		if test.missing == 0 {
			b03 := records["B03"][0]
			if b03[16:79] != a03[16:79] {
				t.Fatalf("complete file: B03 %q differs from A03 %q", b03[16:79], a03[16:79])
			}
			for _, b02 := range records["B02"] {
				if b02[111:113] != "00" || strings.Trim(b02[113:135], "0") != "" {
					t.Fatalf("situated line has days or salary: %q", b02[105:137])
				}
			}
			if !strings.Contains(output.String(), "SO") || !strings.Contains(output.String(), "CS") {
				t.Fatal("situation codes not written")
			}
		}
	}
	if got := cnss.MissingPreEstablishedWarning(3).Message; !strings.Contains(got, "fichier probablement refusé par Damancom : 3 salarié(s) du préétabli sans ligne ; choisissez leur situation") {
		t.Fatalf("warning %q", got)
	}
}
