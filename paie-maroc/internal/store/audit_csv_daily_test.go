package store_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const auditCSVHeader = "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;taux_horaire_mad;taux_journalier_mad\n"

// « Taux journalier MAD » is exported and imported like « Taux horaire MAD »:
// a daily rate switches the row to daily pay (dropping a stored hourly mode),
// both on one row is an error; a new fiche gets « Aucun » as rest day, a
// stored one keeps its own.
func TestEmployeeCSVDailyRateAndRestDay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openStore(t)
	hourly := validEmployee("EMP-C01", "168764720")
	hourly.HourlyPaid, hourly.HourlyRateCentimes = true, 2_000
	if err := db.Upsert(ctx, hourly); err != nil {
		t.Fatal(err)
	}
	net := validEmployee("EMP-C04", "123456789")
	net.GrossCentimes, net.TargetNetCentimes = 0, 400_000
	if err := db.Upsert(ctx, net); err != nil {
		t.Fatal(err)
	}
	csv := auditCSVHeader +
		"EMP-C01;Lina;Benjelloun;AB123456;;;26;0;0;;150,00\n" +
		"EMP-C02;Yassine;Mansouri;BK654321;;;26;0;0;;140,00\n" +
		"EMP-C03;Sara;Alami;BE112233;;;26;0;0;20,00;150,00\n" +
		"EMP-C04;Omar;Haddad;BK112233;;;26;0;0;;150,00\n"
	stats, err := db.ImportCSV(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-C04"); !got.DailyPaid || got.TargetNetCentimes != 0 || len(payroll.Validate(got)) > 0 {
		t.Fatalf("net → brut fiche imported as daily: %+v", got)
	}
	if stats.Imported != 3 || stats.Rejected != 1 || len(stats.Errors) != 1 || !strings.Contains(stats.Errors[0], "un seul mode") {
		t.Fatalf("import = %+v", stats)
	}
	got, _ := db.GetEmployee(ctx, "EMP-C01")
	if !got.DailyPaid || got.DailyRateCentimes != 15_000 || got.HourlyPaid || got.HourlyRateCentimes != 0 {
		t.Fatalf("hourly fiche imported as daily: %+v", got)
	}
	if got.RestDay != "" {
		t.Fatalf("stored fiche's rest day changed to %q", got.RestDay)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-C02"); !got.DailyPaid || got.DailyRateCentimes != 14_000 || got.RestDay != store.RestDayNone {
		t.Fatalf("new daily fiche: daily %v rate %d rest %q", got.DailyPaid, got.DailyRateCentimes, got.RestDay)
	}
	var out bytes.Buffer
	if _, err := db.WriteEmployeesCSV(ctx, &out, nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(out.String(), "\uFEFF")), "\r\n")
	if !strings.HasSuffix(lines[0], ";Taux horaire MAD;Taux journalier MAD;Date d'embauche") {
		t.Fatalf("header: %s", lines[0])
	}
	found := false
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "EMP-C02;") {
			found = strings.Contains(line, ";;140,00;")
		}
	}
	if !found {
		t.Fatalf("EMP-C02 exported without its daily rate: %v", lines[1:])
	}
	// The exported file imports back to the same modes.
	if stats, err := db.ImportCSV(ctx, strings.NewReader(out.String())); err != nil || stats.Rejected != 0 {
		t.Fatalf("re-import: %+v, %v", stats, err)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-C02"); !got.DailyPaid || got.DailyRateCentimes != 14_000 {
		t.Fatalf("re-import: %+v", got)
	}
}

// While the model-v4 gate is blocked, daily rows are refused and new fiches
// keep today's default rest day (Sunday).
func TestEmployeeCSVGatedDailyAndRestDay(t *testing.T) {
	t.Parallel()
	ctx := store.WithDailyRefusal(context.Background(), "bloqué : Agadir")
	db := openStore(t)
	csv := auditCSVHeader +
		"EMP-G01;Lina;Benjelloun;AB123456;;;26;0;0;;150,00\n" +
		"EMP-G02;Yassine;Mansouri;BK654321;;;26;0;5000;;\n"
	stats, err := db.ImportCSV(ctx, strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if stats.Imported != 1 || stats.Rejected != 1 || !strings.Contains(strings.Join(stats.Errors, " "), "Agadir") {
		t.Fatalf("import = %+v", stats)
	}
	if got, _ := db.GetEmployee(ctx, "EMP-G02"); got.RestDay != "" {
		t.Fatalf("gated new fiche rest day %q, want Sunday (empty)", got.RestDay)
	}
}
