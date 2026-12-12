package store_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

func TestLetterheadRoundTripAndValidation(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	empty, err := database.GetLetterhead(ctx)
	if err != nil || empty.LogoPNG != "" {
		t.Fatalf("default = %+v / %v", empty, err)
	}
	saved, err := database.SaveLetterhead(ctx, hrdocs.Letterhead{LogoPosition: "center", Tagline: "Conseil", LegalForm: "SARL", OnPayslips: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := database.GetLetterhead(ctx)
	if err != nil || got != saved {
		t.Fatalf("round trip = %+v / %v", got, err)
	}
	if _, err := database.SaveLetterhead(ctx, hrdocs.Letterhead{LogoPNG: "bm90IGEgcG5n"}); err == nil {
		t.Fatal("non-PNG logo accepted")
	}
}

func TestTemplateSavesAreSanitizedAndVersioned(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	template := hrdocs.Template{ID: "note_service", Title: "Note", Format: hrdocs.FormatHTML}
	for i := 0; i < 12; i++ {
		template.Body = `<p onclick="x()">Version ` + strconv.Itoa(i) + ` <script>alert(1)</script><span data-placeholder="salarie.nom">n</span></p>`
		if _, err := database.SaveDocumentTemplateVersioned(ctx, template, "Admin"); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := database.DocumentTemplate(ctx, "note_service")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Body, "script") || strings.Contains(stored.Body, "onclick") || !strings.Contains(stored.Body, "Version 11") {
		t.Fatalf("stored body = %s", stored.Body)
	}
	history, err := database.DocumentTemplateHistory(ctx, "note_service")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 10 || !strings.Contains(history[0].Body, "Version 11") || history[0].Author != "Admin" {
		t.Fatalf("history = %d, first = %+v", len(history), history[0])
	}
}
