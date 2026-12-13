package sagecheck_test

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/sagecheck"
)

const good = "OD;311226;PAIE202612;617100;;SIEGE;Salaires bruts 12/26 SIEGE;D;1000,50;1000,50;\r\n" +
	"OD;311226;PAIE202612;445250;;SIEGE;IR retenu \xe0 la source 12/26 SIEGE;C;100,00;;100,00\r\n" +
	"OD;311226;PAIE202612;443200;;SIEGE;Net \xe0 payer 12/26 SIEGE;C;900,50;;900,50\r\n"

func options() sagecheck.Options {
	return sagecheck.Options{Period: "2026-12", Journal: "OD", DecimalComma: true,
		Accounts: map[string]bool{"617100": true, "445250": true, "443200": true}}
}

func TestCheckAcceptsABalancedANSIFile(t *testing.T) {
	report := sagecheck.Check([]byte(good), options())
	if !report.OK() || report.LineCount != 3 || report.Total.Debit != 100050 || report.Accounts["443200"].Credit != 90050 {
		t.Fatalf("report = %+v", report)
	}
}

func TestCheckRejects(t *testing.T) {
	for name, content := range map[string]string{
		"utf8":       strings.ReplaceAll(good, "\xe0", "\xc3\xa0"),
		"undefined":  strings.Replace(good, "\xe0", "\x81", 1),
		"quote":      strings.Replace(good, "Net", `"Net"`, 1),
		"lf":         strings.ReplaceAll(good, "\r\n", "\n"),
		"fields":     strings.Replace(good, ";SIEGE;", ";", 1),
		"journal":    strings.Replace(good, "OD;", "AC;", 1),
		"date":       strings.Replace(good, "311226", "311126", 1),
		"badDate":    strings.Replace(good, "311226", "2026-12-31", 1),
		"account":    strings.Replace(good, "617100", "6171", 1),
		"label":      strings.Replace(good, "Salaires bruts", strings.Repeat("x", 30), 1),
		"amount":     strings.Replace(good, "1000,50;1000,50", "1 000,50;1 000,50", 1),
		"decimals":   strings.Replace(good, "100,00;;100,00", "100,0;;100,0", 1),
		"sens":       strings.Replace(good, ";D;", ";X;", 1),
		"unbalanced": strings.Replace(good, "900,50;;900,50", "900,00;;900,00", 1),
		"empty":      "",
	} {
		if sagecheck.Check([]byte(content), options()).OK() {
			t.Errorf("%s: accepted", name)
		}
	}
}
