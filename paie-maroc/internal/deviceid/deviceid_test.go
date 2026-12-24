package deviceid

import (
	"errors"
	"strings"
	"testing"
)

func TestDeriveIsStableSaltedAndChecked(t *testing.T) {
	raw := "7F3C2B10-1A2B-4C5D-8E9F-001122334455"
	id := Derive(raw)
	if len(id) != Length || Derive(raw) != id || Derive(strings.ToLower(raw)) != id {
		t.Fatalf("unstable id %q", id)
	}
	if strings.Contains(id, strings.ToUpper(raw[:6])) {
		t.Fatal("raw machine id visible in the derived id")
	}
	if Derive("other-machine") == id {
		t.Fatal("two machines share an id")
	}
	if parsed, err := Parse(" " + strings.ToLower(Format(id)) + " "); err != nil || parsed != id {
		t.Fatalf("Parse(Format) = %q, %v", parsed, err)
	}
	if got := Format(id); len(got) != 14 || got[4] != '-' || got[9] != '-' {
		t.Fatalf("format %q", got)
	}
}

func TestParseCatchesTypos(t *testing.T) {
	id := Derive("machine-a")
	for i := 0; i < Length; i++ {
		for _, c := range alphabet {
			if byte(c) == id[i] {
				continue
			}
			typo := id[:i] + string(c) + id[i+1:]
			if _, err := Parse(typo); err == nil {
				t.Fatalf("single wrong character accepted: %s for %s", typo, id)
			}
		}
	}
	for i := 0; i+1 < Length; i++ {
		if id[i] == id[i+1] {
			continue
		}
		swapped := id[:i] + string(id[i+1]) + string(id[i]) + id[i+2:]
		if _, err := Parse(swapped); err == nil {
			t.Fatalf("swap accepted: %s for %s", swapped, id)
		}
	}
	if _, err := Parse("ABC"); err == nil {
		t.Fatal("short id accepted")
	}
	// I/L/O typed for 1/0 are read right.
	if strings.ContainsAny(id, "10") {
		confused := strings.NewReplacer("1", "l", "0", "O").Replace(id)
		if got, err := Parse(confused); err != nil || got != id {
			t.Fatalf("confusable letters: %q %v", got, err)
		}
	}
}

func TestCurrentFallsBackToAKeptRandomID(t *testing.T) {
	real := machineID
	machineID = func() (string, error) { return "", errors.New("none") }
	t.Cleanup(func() { machineID = real })
	dir := t.TempDir()
	first, err := Current(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Current(dir)
	if first != again {
		t.Fatalf("fallback id not kept: %s then %s", first, again)
	}
	machineID = func() (string, error) { return "machine-x", nil }
	if id, _ := Current(t.TempDir()); id != Derive("machine-x") {
		t.Fatalf("OS id not used: %s", id)
	}
}

func TestCurrentOnThisMachine(t *testing.T) {
	id, err := Current(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(id); err != nil {
		t.Fatalf("own id does not parse: %s %v", id, err)
	}
}

// Golden vectors, shared with frontend/src/relay-device.test.tsx (the window
// checks the same check character before calling the backend).
func TestDeriveGoldenVectors(t *testing.T) {
	for raw, want := range map[string]string{
		"machine-a":                            "7KMEVY23YD02",
		"7F3C2B10-1A2B-4C5D-8E9F-001122334455": "6GA6RYS7JA3C",
	} {
		if got := Derive(raw); got != want {
			t.Errorf("Derive(%q) = %s, want %s", raw, got, want)
		}
	}
}
