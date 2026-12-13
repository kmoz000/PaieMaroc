package store

import (
	"fmt"
	"strings"
)

// SiteColorPalette is the curated set of site frame colours: twelve hues that
// stay distinguishable (also for common colour-vision deficiencies when paired
// with the site name), each with at least 4.5:1 contrast against white so it can
// carry white text or sit as a border on light surfaces, and chosen to sit next
// to the Radex greens (#02522A first: the main site wears the brand colour).
// Keep in sync with frontend/src/site-colors.ts.
var SiteColorPalette = []string{
	"#02522A", // vert Radex
	"#1E5AA8", // bleu
	"#B54708", // orange
	"#5B3FA6", // violet
	"#0E7490", // cyan
	"#A21C6B", // magenta
	"#4D7C0F", // olive
	"#B42318", // rouge
	"#8A6100", // ocre
	"#0F766E", // sarcelle
	"#7A4E2D", // brun
	"#475467", // ardoise
}

// NormalizeSiteColor upper-cases a palette colour; "" stays "" (automatic).
func NormalizeSiteColor(color string) (string, error) {
	color = strings.ToUpper(strings.TrimSpace(color))
	if color == "" {
		return "", nil
	}
	if !strings.HasPrefix(color, "#") {
		color = "#" + color
	}
	for _, candidate := range SiteColorPalette {
		if candidate == color {
			return color, nil
		}
	}
	return "", fmt.Errorf("color: couleur %q hors de la palette des sites", color)
}

// ValidSiteColor reports whether color is a palette colour.
func ValidSiteColor(color string) bool {
	normalized, err := NormalizeSiteColor(color)
	return err == nil && normalized != ""
}

// DefaultSiteColor picks the first palette colour no other site uses; when all
// twelve are taken it cycles by count, so the choice is still deterministic.
func DefaultSiteColor(used []string) string {
	taken := map[string]bool{}
	for _, color := range used {
		if normalized, err := NormalizeSiteColor(color); err == nil && normalized != "" {
			taken[normalized] = true
		}
	}
	for _, color := range SiteColorPalette {
		if !taken[color] {
			return color
		}
	}
	return SiteColorPalette[len(used)%len(SiteColorPalette)]
}

// assignMissingSiteColors fills empty colours in list order (ListSites order:
// local first, then id) and reports whether anything changed.
func assignMissingSiteColors(sites []Site) bool {
	changed := false
	for i := range sites {
		if ValidSiteColor(sites[i].Color) {
			sites[i].Color, _ = NormalizeSiteColor(sites[i].Color)
			continue
		}
		used := make([]string, 0, len(sites))
		for j := range sites {
			if j != i && ValidSiteColor(sites[j].Color) {
				used = append(used, sites[j].Color)
			}
		}
		sites[i].Color = DefaultSiteColor(used)
		changed = true
	}
	return changed
}
