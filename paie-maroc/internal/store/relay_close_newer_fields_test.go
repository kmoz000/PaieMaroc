package store_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A month closed by a poste of an older model (sv < 2): its snapshots lack
// the half-day and hourly fields, so the closed line keeps those of the line
// held here; from a current poste (sv 2) the snapshot is taken as sent.
func TestOlderPosteCloseKeepsNewerLineFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		sv   int
		keep bool
	}{{"sv0", 0, true}, {"sv1", 1, true}, {"sv2", 2, false}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db := openStore(t)
			const period = "2026-11"
			base := payroll.Employee{ID: "EMP-0042", FirstName: "Nadia", LastName: "Berrada", CIN: "BK123456",
				DaysWorked: 20, GrossCentimes: 400_000, BaseSalaryCentimes: 400_000}
			if err := db.Upsert(ctx, base); err != nil {
				t.Fatal(err)
			}
			if _, err := db.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
				t.Fatal(err)
			}
			local := base
			local.HalfDay, local.HoursWorked = true, 151.5
			local.HourlyPaid, local.HourlyRateCentimes = true, 2_650
			if err := db.SavePeriodEmployee(ctx, period, local); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(base) // what the older poste froze
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "halfDay") || strings.Contains(string(raw), "hourly") {
				t.Fatalf("older snapshot should not carry the new fields: %s", raw)
			}
			snapshots := map[string]string{base.ID: string(raw)}
			closeID := "close-" + tc.name
			if err := db.StagePeriodSnapshots(ctx, closeID, period, snapshots); err != nil {
				t.Fatal(err)
			}
			if err := db.ApplyPeriodClose(store.WithCloserModel(ctx, tc.sv), closeID, period, "", 1, store.SnapshotDigest(snapshots)); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetPeriodEmployee(ctx, period, base.ID)
			if err != nil {
				t.Fatal(err)
			}
			kept := got.HalfDay && got.HoursWorked == 151.5 && got.HourlyPaid && got.HourlyRateCentimes == 2_650
			wiped := !got.HalfDay && got.HoursWorked == 0 && !got.HourlyPaid && got.HourlyRateCentimes == 0
			if tc.keep && !kept {
				t.Fatalf("newer fields lost: halfDay=%v hours=%v hourly=%v rate=%d", got.HalfDay, got.HoursWorked, got.HourlyPaid, got.HourlyRateCentimes)
			}
			if !tc.keep && !wiped {
				t.Fatalf("a current poste's snapshot was patched: halfDay=%v hours=%v hourly=%v rate=%d", got.HalfDay, got.HoursWorked, got.HourlyPaid, got.HourlyRateCentimes)
			}
			if got.DaysWorked != base.DaysWorked || got.GrossCentimes != base.GrossCentimes {
				t.Fatalf("frozen amounts changed: days=%d gross=%d", got.DaysWorked, got.GrossCentimes)
			}
			period2, err := db.GetPeriod(ctx, period)
			if err != nil || period2.Status != "closed" {
				t.Fatalf("month not closed: %+v %v", period2, err)
			}
		})
	}
}
