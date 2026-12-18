package store_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"reflect"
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
	if err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("round trip = %+v / %v", got, err)
	}
	if _, err := database.SaveLetterhead(ctx, hrdocs.Letterhead{LogoPNG: "bm90IGEgcG5n"}); err == nil {
		t.Fatal("non-PNG logo accepted")
	}
}

// The stamp and the signatures are stored with the letterhead (same
// app_settings row, same validation) and come back unchanged.
func TestLetterheadStampAndSignaturesRoundTrip(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	img.Set(5, 5, color.NRGBA{0, 0, 200, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	pngB64 := base64.StdEncoding.EncodeToString(buf.Bytes())
	letterhead := hrdocs.Letterhead{Tagline: "Conseil", StampPNG: pngB64, Signatories: []hrdocs.Signatory{
		{ID: "drh", Name: "Karim Alaoui", Title: "Le Directeur des RH", ImagePNG: pngB64},
		{ID: "dg", Name: "Salma Idrissi", Title: "Directrice générale"},
	}}
	if _, err := database.SaveLetterhead(ctx, letterhead); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetLetterhead(ctx)
	if err != nil || got.StampPNG != pngB64 || !reflect.DeepEqual(got.Signatories, letterhead.Signatories) {
		t.Fatalf("round trip = %+v / %v", got.Signatories, err)
	}
	bad := letterhead
	bad.Signatories = []hrdocs.Signatory{{ID: "drh", Name: "A", ImagePNG: "bm90IGEgcG5n"}}
	if _, err := database.SaveLetterhead(ctx, bad); err == nil {
		t.Fatal("non-PNG signature accepted")
	}
	if kept, _ := database.GetLetterhead(ctx); kept.StampPNG != pngB64 || len(kept.Signatories) != 2 {
		t.Fatal("rejected save changed the stored letterhead")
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
