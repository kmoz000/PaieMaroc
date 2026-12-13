package telemetry

import (
	"strings"
	"testing"
)

// Realistic payroll-ish strings: nothing identifying may survive.
var leaks = []string{
	"BE152487", "AB123456", "168764720", "011780000012345678901234", "011 780 0000123456789012 34",
	"karim.benali@atlas.ma", "Karim", "Benali", "BENALI", "Lina", "Benjelloun", "Atlas Conseil",
	"12 345,67", "6 000", "8450.00", "4 250,50", "kimo", "PC-KIMO", "0661234567",
	"كريم", "بنعلي", "850", "75 DH", "300",
}

func TestScrubMessageRemovesPayrollData(t *testing.T) {
	s := Scrubber{Secrets: []string{"kimo", "/Users/kimo", "PC-KIMO"}}
	inputs := []string{
		`pq: duplicate key value violates unique constraint "employees_cin_key" (SQLSTATE 23505)` + "\nDETAIL: Key (cin)=(BE152487) already exists.",
		"salarié Karim BENALI (CIN AB123456, CNSS 168764720) RIB 011 780 000012345678901234 — karim.benali@atlas.ma",
		"net 12 345,67 MAD, brut 8450.00, plafond 6 000 MAD dans C:\\Users\\kimo\\AppData\\Roaming\\RadexPaieRH\\paie.db",
		"société « Atlas Conseil » /Users/kimo/Library/Application Support/RadexPaieRH/x.json sur PC-KIMO",
		"ERROR: insert or update on table \"payslips\" violates foreign key\nPARAMS: $1 = 'Lina', $2 = 'Benjelloun', $3 = '4 250,50'",
		"salarié Lina Benjelloun introuvable, téléphone 0661234567, RIB 011780000012345678901234",
		"employee AB123456: net=4 250,50",
		"salarié nommé Benali. Dossier incomplet",
		"lookup Benali(AT-0018) failed",
		"utilisateur Karim.Benali bloqué",
		"الموظف كريم بنعلي غير موجود",
		"prime 850 MAD, indemnité 75 DH, avance 300 €",
	}
	for _, input := range inputs {
		out := s.Message(input, 1000)
		for _, secret := range leaks {
			if strings.Contains(out, secret) {
				t.Errorf("leak %q in %q (from %q)", secret, out, input)
			}
		}
	}
	if out := s.Message(inputs[0], 1000); !strings.Contains(out, "SQLSTATE 23505") {
		t.Errorf("SQLSTATE lost: %q", out)
	}
	if out := s.Message(inputs[2], 1000); !strings.Contains(out, "<path>/paie.db") {
		t.Errorf("path not made relative: %q", out)
	}
}

func TestScrubKeepsErrorShape(t *testing.T) {
	s := Scrubber{}
	cases := map[string]string{
		"TypeError: Cannot read properties of undefined (reading 'name')": "TypeError: Cannot read properties of undefined (…)",
		"runtime error: index out of range [3] with length 3":             "runtime error: index out of range [3] with length 3",
		"version 1.25.3 refused":                                          "version 1.25.3 refused",
		"context deadline exceeded":                                       "context deadline exceeded",
	}
	for input, want := range cases {
		if got := s.Message(input, 1000); got != want {
			t.Errorf("Message(%q) = %q, want %q", input, got, want)
		}
	}
	// Code qualifiers keep their capitalised member; names joined by a dot do not.
	if got := s.Message("pq: errors.New failed in (*App).Run", 1000); got != "pq: errors.New failed in (…).Run" {
		t.Errorf("code qualifier: %q", got)
	}
	if got := s.Message(strings.Repeat("é", 50), 10); got != strings.Repeat("é", 10) {
		t.Errorf("cap by runes: %q", got)
	}
}

func TestStackKeepsOnlyFrames(t *testing.T) {
	stack := strings.Join([]string{
		"panic: salarié Karim Benali introuvable [recovered]",
		"goroutine 7 [running]:",
		"main.(*App).CalculatePayroll(0xc0001, {0xc0002, 0x3})",
		"\t/Users/kimo/Desktop/kmoz000/PaieMaroc/paie-maroc/app.go:362 +0x1d",
		"github.com/jackc/pgx/v5.(*Conn).Query(...)",
		"\t/Users/kimo/go/pkg/mod/github.com/jackc/pgx/v5@v5.7.1/conn.go:12 +0x4",
		"runtime/debug.Stack()",
		"\tC:/Program Files/Go/src/runtime/debug/stack.go:26 +0x5e",
		"    at renderPayslip (wails://wails/assets/index-abc.js?user=karim:12:34)",
		"renderRow@wails://wails/assets/index-abc.js:5:6",
		"created by main.(*App).startRelay in goroutine 1",
	}, "\n")
	out := Stack(stack, 64)
	for _, bad := range []string{"kimo", "Karim", "Benali", "0xc0001", "karim", "Program Files"} {
		if strings.Contains(out, bad) {
			t.Errorf("leak %q in stack:\n%s", bad, out)
		}
	}
	for _, want := range []string{"paie-maroc/app.go:362", "github.com/jackc/pgx/v5@v5.7.1/conn.go:12", "runtime/debug/stack.go:26",
		"at renderPayslip (index-abc.js:12:34)", "renderRow@index-abc.js:5:6", "main.(*App).CalculatePayroll(...)", "created by main.(*App).startRelay"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in stack:\n%s", want, out)
		}
	}
	frames := Frames(out, 5)
	if len(frames) == 0 || frames[0] != "main.(*App).CalculatePayroll" {
		t.Errorf("frames = %v", frames)
	}
}

func TestRange(t *testing.T) {
	for n, want := range map[int]string{0: "0", 1: "1-9", 9: "1-9", 10: "10-49", 49: "10-49", 50: "50-199", 199: "50-199", 200: "200-999", 999: "200-999", 1000: "1000+", 50000: "1000+"} {
		if got := Range(n); got != want {
			t.Errorf("Range(%d) = %q, want %q", n, got, want)
		}
	}
}
