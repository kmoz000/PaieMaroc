package updater

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixed(on, set bool) func() (bool, bool) { return func() (bool, bool) { return on, set } }

func TestSilentPolicyPrecedence(t *testing.T) {
	unset := fixed(false, false)
	cases := []struct {
		name            string
		pref            bool
		hklm, hkcu, env func() (bool, bool)
		wantOn          bool
		wantPolicy      string
	}{
		{"user choice off by default", false, unset, unset, unset, false, ""},
		{"user choice on", true, unset, unset, unset, true, ""},
		{"env forces on", false, unset, unset, fixed(true, true), true, "env"},
		{"HKCU beats env", false, unset, fixed(false, true), fixed(true, true), false, "hkcu"},
		{"HKLM beats HKCU", true, fixed(true, true), fixed(false, true), unset, true, "hklm"},
		{"HKLM forces off over user", true, fixed(false, true), unset, unset, false, "hklm"},
	}
	for _, c := range cases {
		got := ResolveSilent(c.pref, []PolicySource{{"hklm", c.hklm}, {"hkcu", c.hkcu}, {"env", c.env}})
		if got.Enabled != c.wantOn || got.Policy != c.wantPolicy {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestParsePolicyFlagAndEnv(t *testing.T) {
	for value, want := range map[string][2]bool{"1": {true, true}, " 0 ": {false, true}, "": {false, false}, "oui": {false, false}, "2": {false, false}} {
		on, set := ParsePolicyFlag(value)
		if on != want[0] || set != want[1] {
			t.Errorf("ParsePolicyFlag(%q) = %v %v", value, on, set)
		}
	}
	t.Setenv(SilentPolicyEnv, "1")
	if on, set := EnvPolicy().Read(); !on || !set {
		t.Fatal("env policy not read")
	}
	sources := DefaultPolicySources()
	if last := sources[len(sources)-1]; last.Name != EnvPolicy().Name {
		t.Fatalf("the environment variable must come after registry policies: %q", last.Name)
	}
}

func TestSilentPreferencePersistsAndPolicyLocksIt(t *testing.T) {
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: filepath.Join(t.TempDir(), "PaieMaroc.exe")})
	if st := h.service("1.0.0").Status(); st.SilentUpdates || st.SilentUpdatesPolicy != "" {
		t.Fatalf("silent updates must be off by default: %+v", st)
	}
	st, err := h.service("1.0.0").SetSilentUpdates(true)
	if err != nil || !st.SilentUpdates {
		t.Fatalf("enable: %+v %v", st, err)
	}
	// Kept across restarts, and not in state.json (rewritten by older releases).
	if st := h.service("1.0.0").Status(); !st.SilentUpdates {
		t.Fatalf("preference lost: %+v", st)
	}
	if state, _ := os.ReadFile(filepath.Join(h.stateDir, stateFile)); bytes.Contains(state, []byte("silent")) {
		t.Fatal("preference leaked into state.json")
	}

	forcedOff := NewService(Config{Version: "1.0.0", Layout: h.layout, StateDir: h.stateDir, BaseURL: h.http.URL + "/",
		PublicKey: h.service("1.0.0").cfg.PublicKey, System: h.system(),
		Policies: []PolicySource{{Name: "stratégie machine (HKLM)", Read: fixed(false, true)}}})
	if st := forcedOff.Status(); st.SilentUpdates || st.SilentUpdatesPolicy != "stratégie machine (HKLM)" {
		t.Fatalf("policy ignored: %+v", st)
	}
	if _, err := forcedOff.SetSilentUpdates(true); !errors.Is(err, ErrSilentPolicy) {
		t.Fatalf("policy-controlled setting changed: %v", err)
	}
	if !LoadPreferences(h.stateDir).SilentUpdates {
		t.Fatal("refused change must not touch the stored preference")
	}
}

// Silent mode changes nothing in the swap: the staged update is applied at
// the next start, verified, and rolled back after unhealthy starts.
func TestSilentUpdateSwapsAtNextStartAndStillRollsBack(t *testing.T) {
	install := t.TempDir()
	exe := filepath.Join(install, "PaieMaroc.exe")
	old, next := fakeExe("1.0.0"), fakeExe("1.1.0")
	os.WriteFile(exe, old, 0o755)
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, next)
	svc := h.service("1.0.0")
	if _, err := svc.SetSilentUpdates(true); err != nil {
		t.Fatal(err)
	}
	if st := svc.Check(context.Background()); st.State != "ready" || !st.SilentUpdates {
		t.Fatalf("%+v", st)
	}
	// No restart click: the next launch swaps.
	if exit, err := h.swapper("1.0.0").Bootstrap(); !exit || err != nil {
		t.Fatalf("no swap at next start: %v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("new version not installed")
	}
	for attempt := 1; attempt <= MaxUnhealthyStarts; attempt++ {
		h.swapper("1.1.0").Bootstrap()
	}
	if exit, err := h.swapper("1.1.0").Bootstrap(); !exit || err != nil {
		t.Fatalf("rollback: %v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
		t.Fatal("previous version not restored")
	}
	if st := h.service("1.0.0").Status(); st.RolledBackFrom != "1.1.0" || !st.SilentUpdates {
		t.Fatalf("%+v", st)
	}
}

func TestManagedLayoutNeverSwaps(t *testing.T) {
	h := newHarness(t, ManagedLayout(PlatformWindows))
	if exit, err := h.swapper("1.0.0").Bootstrap(); exit || err != nil {
		t.Fatalf("%v %v", exit, err)
	}
	h.publish("1.1.0", PlatformWindows, KindExe, []byte("next"))
	st := h.service("1.0.0").Check(context.Background())
	// The new version is announced (App Installer installs it), but only the
	// manifest is fetched: no payload download, nothing staged.
	if st.State != "available" || st.AvailableVersion != "1.1.0" || st.Mode != ModeManaged {
		t.Fatalf("managed check: %+v", st)
	}
	for _, r := range h.server.requests {
		if !strings.Contains(r.URL.Path, "manifest") {
			t.Fatalf("managed install downloaded %s", r.URL.Path)
		}
	}
	if state, _ := LoadState(h.stateDir); state.Pending != nil {
		t.Fatalf("managed install staged an update: %+v", state.Pending)
	}
}
