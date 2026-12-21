package sagekit_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagekit"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The kit chart is the chart of the Sage settings: with AMO on the CNSS 4441
// (default), no 4445 account is listed (it was a hard-coded list), every
// account the OD posts to is in it, and the shipped docs kit matches.
func TestSageKitChartFollowsSettings(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation annuelle: test long")
	}
	ctx := context.Background()
	db, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.LoadYearSimulation(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	kit, err := sagekit.Build(ctx, db, "2026-12", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, line := range exporter.SageChart(kit.Config) {
		want[line.Account] = true
	}
	if len(kit.Accounts) != len(want) {
		t.Fatalf("kit chart %v, settings chart %v", kit.Accounts, want)
	}
	for _, account := range kit.Accounts {
		if !want[account] || account == exporter.LegacyAMOAccount {
			t.Fatalf("kit chart lists %s (settings chart %v)", account, want)
		}
	}
	for _, line := range kit.Report.Lines {
		if !want[line.Account] {
			t.Fatalf("OD posts to %s, absent from the chart", line.Account)
		}
	}
	// The shipped OD sample is the one the engine produces today.
	shipped, err := os.ReadFile(filepath.Join("..", "..", "docs", "sage-i7-kit", kit.OD.Name))
	if err == nil && string(shipped) != string(kit.OD.Content) {
		t.Errorf("docs/sage-i7-kit/%s is stale: regenerate it (PAIEMAROC_SAGE_KIT_DIR)", kit.OD.Name)
	}
	plan, err := os.ReadFile(filepath.Join("..", "..", "docs", "sage-i7-kit", "PLAN_COMPTABLE_PAIE.csv"))
	if err == nil && strings.Contains(string(plan), "\n4445") {
		t.Errorf("docs PLAN_COMPTABLE_PAIE.csv still lists the AMO 4445 account")
	}
}
