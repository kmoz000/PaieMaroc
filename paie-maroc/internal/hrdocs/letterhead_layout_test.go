package hrdocs

import (
	"strings"
	"testing"
)

// The classic header puts the logo and the company block on one row: the
// taller one starts on the top line, the shorter one is centred on it.
func TestLetterheadRowCentresTheShorterSide(t *testing.T) {
	cases := []struct {
		name                         string
		logoH, textH                 float64
		wantLogo, wantText, wantRowH float64
	}{
		{"logo taller", 18, 12, 0, 3, 18},
		{"text taller", 10, 16, 3, 0, 16},
		{"no logo", 0, 14, 7, 0, 14},
		{"same height", 15, 15, 0, 0, 15},
	}
	for _, tc := range cases {
		logo, text, row := letterheadRow(tc.logoH, tc.textH)
		if logo != tc.wantLogo || text != tc.wantText || row != tc.wantRowH {
			t.Errorf("%s: got logo %v text %v row %v", tc.name, logo, text, row)
		}
	}
}

// The HTML preview lays the header out like the PDF: logo first, the company
// block beside it in its own column, tagline and lines in order.
func TestLetterheadHTMLPutsLogoBesideCompanyBlock(t *testing.T) {
	c := testCompany()
	l := Letterhead{LogoPNG: "QUJD", Tagline: "Site Agadir", Phone: "05 22 00 00 00", Email: "rh@atlas.ma"}
	got := letterheadHTML(c, l)
	if !strings.HasPrefix(got, `<div class="letterhead"><img alt="" src="data:image/png;base64,QUJD"><div class="lh-text"><strong>ATLAS HOSPITALITY SARL</strong><em>Site Agadir</em>`) {
		t.Fatalf("logo and company block not side by side: %s", got)
	}
	if !strings.Contains(got, `<small>45, bd Mohammed V — Casablanca</small><small>Tél. 05 22 00 00 00 · rh@atlas.ma</small></div></div>`) {
		t.Fatalf("address and contact lines missing: %s", got)
	}
	if noLogo := letterheadHTML(c, Letterhead{}); strings.Contains(noLogo, "<img") || !strings.HasPrefix(noLogo, `<div class="letterhead"><div class="lh-text">`) {
		t.Fatalf("header without logo: %s", noLogo)
	}
	if centred := letterheadHTML(c, Letterhead{LogoPNG: "QUJD", LogoPosition: "center"}); !strings.HasPrefix(centred, `<div class="letterhead is-center">`) {
		t.Fatalf("centred logo position lost: %s", centred)
	}
}
