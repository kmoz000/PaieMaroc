package store_test

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func siteColor(t *testing.T, database *store.Store, id string) string {
	t.Helper()
	sites, err := database.ListSites(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range sites {
		if site.ID == id {
			return site.Color
		}
	}
	t.Fatalf("site %s missing", id)
	return ""
}

func TestDefaultSiteColorIsDeterministicAndDistinct(t *testing.T) {
	if got := store.DefaultSiteColor(nil); got != "#02522A" {
		t.Fatalf("first colour = %s", got)
	}
	if got := store.DefaultSiteColor([]string{"#02522a", "", "#B54708"}); got != "#1E5AA8" {
		t.Fatalf("first free colour = %s", got)
	}
	all := append([]string(nil), store.SiteColorPalette...)
	if got := store.DefaultSiteColor(all); got != store.SiteColorPalette[0] {
		t.Fatalf("full palette cycles by count: %s", got)
	}
	seen := map[string]bool{}
	for _, color := range store.SiteColorPalette {
		if seen[color] || len(color) != 7 || color[0] != '#' || strings.ToUpper(color) != color {
			t.Fatalf("palette entry %q", color)
		}
		seen[color] = true
	}
	for _, bad := range []string{"#123456", "red", "#02522", "javascript:alert(1)"} {
		if _, err := store.NormalizeSiteColor(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	if got, err := store.NormalizeSiteColor(" 5b3fa6 "); err != nil || got != "#5B3FA6" {
		t.Fatalf("normalize = %q %v", got, err)
	}
}

func TestSaveSiteAssignsAndValidatesColor(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if got := siteColor(t, database, "SITE-01"); got != "#02522A" {
		t.Fatalf("seeded main site colour = %q", got)
	}
	second, err := database.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true})
	if err != nil || second.Color != "#1E5AA8" {
		t.Fatalf("auto colour = %q / %v", second.Color, err)
	}
	third, err := database.SaveSite(ctx, store.Site{ID: "SITE-03", Name: "Fès", Enabled: true})
	if err != nil || third.Color != "#B54708" {
		t.Fatalf("auto colour 3 = %q / %v", third.Color, err)
	}
	if _, err := database.SaveSite(ctx, store.Site{ID: "SITE-04", Name: "Rabat", Color: "#123456"}); err == nil || !strings.HasPrefix(err.Error(), "color:") {
		t.Fatalf("off-palette colour accepted: %v", err)
	}
	// Explicit colour (any case), then an update without colour keeps it.
	if saved, err := database.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Color: "#a21c6b", Enabled: true}); err != nil || saved.Color != "#A21C6B" {
		t.Fatalf("explicit colour = %q / %v", saved.Color, err)
	}
	if saved, err := database.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir Centre", Enabled: true}); err != nil || saved.Color != "#A21C6B" {
		t.Fatalf("colour lost on update = %q / %v", saved.Color, err)
	}
	// The freed blue goes to the next new site.
	if saved, err := database.SaveSite(ctx, store.Site{ID: "SITE-05", Name: "Tanger", Enabled: true}); err != nil || saved.Color != "#1E5AA8" {
		t.Fatalf("next free colour = %q / %v", saved.Color, err)
	}
}

// stripColumn rewrites a backup as an older version would have written it,
// without one column of one table.
func stripColumn(t *testing.T, src, dst, table, column string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	zr, err := gzip.NewReader(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	zw := gzip.NewWriter(out)
	scanner := bufio.NewScanner(zr)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	drop := -1
	first := true
	for scanner.Scan() {
		line := scanner.Bytes()
		if first {
			first = false
			var header map[string]any
			if err := json.Unmarshal(line, &header); err != nil {
				t.Fatal(err)
			}
			for _, raw := range header["tables"].([]any) {
				entry := raw.(map[string]any)
				if entry["name"] != table {
					continue
				}
				columns := entry["columns"].([]any)
				for i, name := range columns {
					if name == column {
						drop = i
					}
				}
				entry["columns"] = append(columns[:drop:drop], columns[drop+1:]...)
			}
			if drop < 0 {
				t.Fatalf("column %s.%s not in backup", table, column)
			}
			line, _ = json.Marshal(header)
		} else {
			var row struct {
				T string `json:"t"`
				R []any  `json:"r"`
			}
			if err := json.Unmarshal(line, &row); err != nil {
				t.Fatal(err)
			}
			if row.T == table {
				row.R = append(row.R[:drop:drop], row.R[drop+1:]...)
				line, _ = json.Marshal(row)
			}
		}
		zw.Write(append(append([]byte(nil), line...), '\n'))
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBackupCarriesSiteColorAndOldBackupsGetOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	source := openStore(t)
	if err := source.Upsert(ctx, validEmployee("EMP-001", "")); err != nil {
		t.Fatal(err)
	}
	if _, err := source.SaveSite(ctx, store.Site{ID: "SITE-02", Name: "Agadir", Color: "#A21C6B", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "avec-couleur"+store.BackupExtension)
	if err := source.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	restored := openStore(t)
	if _, err := restored.Restore(ctx, path); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := siteColor(t, restored, "SITE-02"); got != "#A21C6B" {
		t.Fatalf("restored colour = %q", got)
	}

	old := filepath.Join(dir, "ancienne"+store.BackupExtension)
	stripColumn(t, path, old, "sites", "color")
	legacy := openStore(t)
	if _, err := legacy.Restore(ctx, old); err != nil {
		t.Fatalf("Restore old backup: %v", err)
	}
	// Colours are assigned in list order (local site first) and persisted.
	if a, b := siteColor(t, legacy, "SITE-01"), siteColor(t, legacy, "SITE-02"); a != "#02522A" || b != "#1E5AA8" {
		t.Fatalf("backfilled colours = %q %q", a, b)
	}
	if got := siteColor(t, legacy, "SITE-02"); got != "#1E5AA8" {
		t.Fatalf("backfill not stable: %q", got)
	}
}
