package brand

import "testing"

func TestEnvPrefersNewNameAndFallsBackToLegacy(t *testing.T) {
	t.Setenv("RADEXPAIERH_X_TEST", "")
	t.Setenv("PAIEMAROC_X_TEST", " old ")
	if got := Env("X_TEST"); got != "old" {
		t.Fatalf("legacy fallback = %q", got)
	}
	t.Setenv("RADEXPAIERH_X_TEST", "new")
	if got := Env("X_TEST"); got != "new" {
		t.Fatalf("new name = %q", got)
	}
}
