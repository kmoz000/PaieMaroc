package osperm

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	outputs map[string]string
	errs    map[string]error
	calls   []string
}

func (f *fakeRunner) run(_ context.Context, name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	for prefix, err := range f.errs {
		if strings.HasPrefix(key, prefix) {
			return f.outputs[prefix], err
		}
	}
	for prefix, out := range f.outputs {
		if strings.HasPrefix(key, prefix) {
			return out, nil
		}
	}
	return "", errors.New("not found")
}

func byID(checks []Check) map[string]Check {
	out := map[string]Check{}
	for _, c := range checks {
		out[c.ID] = c
	}
	return out
}

func TestWindowsChecksDetectMissingRuleAndPublicNetwork(t *testing.T) {
	t.Parallel()
	fake := &fakeRunner{outputs: map[string]string{
		"powershell -NoProfile -NonInteractive -Command (Get-NetConnectionProfile)": "Public\r\n",
		"powershell -NoProfile -NonInteractive -Command (Get-Printer":               "2\r\n",
	}, errs: map[string]error{"netsh advfirewall firewall show": errors.New("exit 1")}}
	system := &System{Run: fake.run}
	checks := byID(system.Checks(context.Background(), Options{OS: "windows", DataDir: t.TempDir(), Executable: `C:\Program Files\PaieMaroc\PaieMaroc.exe`, CollectorPort: 8081}))
	if checks[CheckDataDir].Status != StatusOK {
		t.Errorf("data dir = %+v", checks[CheckDataDir])
	}
	if c := checks[CheckFirewall]; c.Status != StatusMissing || !c.CanRequest || !strings.Contains(c.Detail, "8081") {
		t.Errorf("firewall = %+v", c)
	}
	if c := checks[CheckNetworkProfile]; c.Status != StatusWarning || !strings.Contains(c.Detail, "Privé") {
		t.Errorf("network = %+v", c)
	}
	if c := checks[CheckPrinters]; c.Status != StatusOK || !strings.Contains(c.Detail, "2 imprimante") {
		t.Errorf("printers = %+v", c)
	}
}

func TestWindowsFirewallRequestUsesUACElevation(t *testing.T) {
	t.Parallel()
	fake := &fakeRunner{outputs: map[string]string{
		"powershell -NoProfile -NonInteractive -Command Start-Process": "",
		"netsh advfirewall firewall show":                              "Rule Name: " + FirewallRuleName,
	}}
	system := &System{Run: fake.run}
	check, err := system.Request(context.Background(), CheckFirewall, Options{OS: "windows", DataDir: t.TempDir(), Executable: `C:\Program Files\PaieMaroc\PaieMaroc.exe`, CollectorPort: 8081})
	if err != nil {
		t.Fatal(err)
	}
	if check.Status != StatusOK {
		t.Fatalf("after request = %+v", check)
	}
	var elevated string
	for _, call := range fake.calls {
		if strings.Contains(call, "Start-Process") {
			elevated = call
		}
	}
	for _, want := range []string{"-Verb RunAs", `program="C:\Program Files\PaieMaroc\PaieMaroc.exe"`, `name="` + FirewallRuleName + `"`, "profile=private,domain"} {
		if !strings.Contains(elevated, want) {
			t.Errorf("elevated command %q missing %q", elevated, want)
		}
	}
}

func TestMacLocalNetworkDeniedIsReported(t *testing.T) {
	t.Parallel()
	system := &System{
		Run: (&fakeRunner{outputs: map[string]string{"lpstat": "printer HP_LaserJet is idle.\n", "/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate": "Firewall is disabled. (State = 0)"}}).run,
		Dial: func(context.Context, string) error {
			return errors.New("dial tcp 192.168.1.201:4370: connect: no route to host")
		},
	}
	checks := byID(system.Checks(context.Background(), Options{OS: "darwin", DataDir: t.TempDir(), DeviceHosts: []string{"192.168.1.201:4370"}}))
	if c := checks[CheckLocalNetwork]; c.Status != StatusMissing || !c.CanRequest {
		t.Errorf("local network = %+v", c)
	}
	if c := checks[CheckFirewall]; c.Status != StatusOK {
		t.Errorf("firewall = %+v", c)
	}
	if c := checks[CheckPrinters]; c.Status != StatusOK {
		t.Errorf("printers = %+v", c)
	}
}

func TestDataDirNotWritable(t *testing.T) {
	t.Parallel()
	check := checkDataDir("/nonexistent-root-dir/paie")
	if check.Status != StatusMissing || !check.CanRequest {
		t.Fatalf("check = %+v", check)
	}
}

func TestParsersAndUnsupportedRequest(t *testing.T) {
	t.Parallel()
	if got := ParseNetworkCategories("Private,Public\r\nDomainAuthenticated"); len(got) != 3 || got[1] != "Public" {
		t.Fatalf("categories = %v", got)
	}
	if countPrinters("darwin", "printer A is idle\nprinter B disabled\n") != 2 || countPrinters("windows", " 3 ") != 3 {
		t.Fatal("printer counting")
	}
	system := &System{Run: (&fakeRunner{}).run}
	if _, err := system.Request(context.Background(), CheckNetworkProfile, Options{OS: "darwin"}); err == nil {
		t.Fatal("network profile request must be unsupported on macOS")
	}
}
