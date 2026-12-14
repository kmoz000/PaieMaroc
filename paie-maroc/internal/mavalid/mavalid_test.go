package mavalid

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type vectorSet struct {
	Valid   [][2]string `json:"valid"`
	Invalid []string    `json:"invalid"`
}

func loadVectors(t *testing.T) map[string]vectorSet {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	sets := map[string]vectorSet{}
	for name, value := range all {
		if strings.HasPrefix(name, "_") {
			continue
		}
		var set vectorSet
		if err := json.Unmarshal(value, &set); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sets[name] = set
	}
	return sets
}

var validators = map[string]func(string) (string, error){
	"ice": ICE, "if": IF, "rc": RC, "taxePro": TaxePro, "cnssAffiliate": CNSSAffiliate,
	"cnssNumber": CNSSNumber, "cin": CIN, "rib": RIB, "phone": Phone, "email": Email,
	"postalCode": PostalCode, "cimr": CIMRNumber, "mutuelle": MutuelleNumber,
	"passport": Passport, "residenceCard": ResidenceCard,
}

func TestSharedVectors(t *testing.T) {
	sets := loadVectors(t)
	if len(sets) != len(validators) {
		t.Fatalf("vectors cover %d validators, package has %d", len(sets), len(validators))
	}
	for name, validate := range validators {
		set, ok := sets[name]
		if !ok {
			t.Fatalf("no vectors for %s", name)
		}
		if got, err := validate(""); got != "" || err != nil {
			t.Errorf("%s(\"\") = %q, %v; empty must pass", name, got, err)
		}
		for _, pair := range set.Valid {
			got, err := validate(pair[0])
			if err != nil || got != pair[1] {
				t.Errorf("%s(%q) = %q, %v; want %q, nil", name, pair[0], got, err, pair[1])
			}
		}
		for _, input := range set.Invalid {
			if _, err := validate(input); err == nil {
				t.Errorf("%s(%q) accepted, want an error", name, input)
			}
		}
	}
}

func TestKeyMessages(t *testing.T) {
	cases := []struct {
		name  string
		check func(string) (string, error)
		input string
		want  string
	}{
		{"ice key", ICE, "001561191000065", MsgICEKey},
		{"ice length", ICE, "0015611910000", MsgICELength},
		{"rib key", RIB, "007780000012345678901208", MsgRIBKey},
		{"rib length", RIB, "0077800000123456789012", MsgRIBLength},
		{"cnss key", CNSSNumber, "123456789", MsgCNSSKey},
		{"cnss length", CNSSNumber, "12345678", MsgCNSSLength},
	}
	for _, tc := range cases {
		if _, err := tc.check(tc.input); err == nil || err.Error() != tc.want {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestKeysRoundTrip(t *testing.T) {
	key, err := RIBKey("0077800000123456789012")
	if err != nil || key != "09" {
		t.Fatalf("RIBKey = %q, %v", key, err)
	}
	if _, err := RIBKey("007780000012345678901"); err == nil {
		t.Fatal("RIBKey accepted 21 digits")
	}
	if _, err := RIBKey("00778000001234567890AB"); err == nil {
		t.Fatal("RIBKey accepted letters")
	}
	key, err = ICEKey("0015611910000")
	if err != nil || key != "66" {
		t.Fatalf("ICEKey = %q, %v", key, err)
	}
	// A key of 97 − 0 is impossible: n×100 mod 97 is never 0 unless n is.
	if key, _ := ICEKey("0000000000000"); key != "97" {
		t.Fatalf("ICEKey(0) = %q", key)
	}
	if !CheckDigit("6389408") || CheckDigit("6389401") || CheckDigit("1") {
		t.Fatal("CheckDigit")
	}
}

func TestText(t *testing.T) {
	if got, err := Text("  Atlas  ", 10); err != nil || got != "Atlas" {
		t.Fatalf("Text = %q, %v", got, err)
	}
	if _, err := Text(strings.Repeat("é", 81), NameMaxLength); err == nil || err.Error() != "80 caractères maximum." {
		t.Fatalf("Text length error = %v", err)
	}
	if _, err := Text(strings.Repeat("é", 80), NameMaxLength); err != nil {
		t.Fatalf("80 runes refused: %v", err)
	}
	if _, err := Text("a\x00b", 10); err == nil {
		t.Fatal("control character accepted")
	}
}
