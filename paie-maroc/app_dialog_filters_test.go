package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCNSSPreEstablishedFiltersPerOS(t *testing.T) {
	if got := cnssPreEstablishedFilters("darwin"); len(got) != 0 {
		t.Fatalf("macOS must not filter (Wails turns DS_* into an extension that matches nothing): %+v", got)
	}
	got := cnssPreEstablishedFilters("windows")
	if len(got) != 1 || !strings.Contains(got[0].Pattern, "DS_*") || !strings.Contains(got[0].Pattern, "*.txt") {
		t.Fatalf("Windows keeps the DS_* and *.txt globs: %+v", got)
	}
}

// Every literal dialog filter outside the per-OS helper must be "*.<ext>":
// Wails on macOS strips "*." and asks a UTType for the rest, so any other
// glob silently hides the files it meant to offer.
func TestDialogFilterLiteralsAreExtensionGlobs(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`Pattern:\s*"([^"]*)"\s*[,}]`)
	ext := regexp.MustCompile(`^\*\.[A-Za-z0-9]+$`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "app_dialog_filters.go" {
			continue
		}
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range literal.FindAllStringSubmatch(string(content), -1) {
			for _, pattern := range strings.Split(match[1], ";") {
				if !ext.MatchString(strings.TrimSpace(pattern)) {
					t.Errorf("%s: filter pattern %q is not \"*.<ext>\" (greyed out on macOS)", file, pattern)
				}
			}
		}
	}
}
