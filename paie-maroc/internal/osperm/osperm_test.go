package osperm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// fakeFolders points the files check at temp folders; denied maps a folder
// name to an injected EPERM (TCC denial) without touching the real home.
func fakeFolders(t *testing.T, denied map[string]bool, missing string) (*System, *fakeRunner) {
	t.Helper()
	root := t.TempDir()
	folders := []Folder{}
	byPath := map[string]string{}
	for _, name := range []string{"Documents", "Bureau", "Téléchargements"} {
		path := filepath.Join(root, name)
		if name != missing {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		folders = append(folders, Folder{Name: name, Path: path})
		byPath[path] = name
	}
	fake := &fakeRunner{outputs: map[string]string{"open x-apple.systempreferences:": ""}}
	system := &System{
		Run:         fake.run,
		UserFolders: func() []Folder { return folders },
		ProbeWrite: func(dir string) error {
			if denied[byPath[dir]] {
				return &fs.PathError{Op: "open", Path: dir, Err: syscall.EPERM}
			}
			return ProbeWrite(dir)
		},
	}
	return system, fake
}

func filesByID(system *System, options Options) Check {
	return byID(system.Checks(context.Background(), options))[CheckFiles]
}

func TestMacFilesAllWritable(t *testing.T) {
	t.Parallel()
	system, _ := fakeFolders(t, nil, "")
	if c := filesByID(system, Options{OS: "darwin", DataDir: t.TempDir(), ProbeFiles: true}); c.Status != StatusOK || c.CanRequest {
		t.Fatalf("files = %+v", c)
	}
}

func TestMacFilesDeniedOpensPrivacySettings(t *testing.T) {
	t.Parallel()
	system, fake := fakeFolders(t, map[string]bool{"Documents": true, "Bureau": true}, "")
	options := Options{OS: "darwin", DataDir: t.TempDir(), ProbeFiles: true}
	c := filesByID(system, options)
	if c.Status != StatusMissing || !c.CanRequest || c.ActionLabel != "Autoriser" ||
		!strings.Contains(c.Detail, "Documents, Bureau") || strings.Contains(c.Detail, "Téléchargements") {
		t.Fatalf("files = %+v", c)
	}
	after, err := system.Request(context.Background(), CheckFiles, options)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusMissing {
		t.Errorf("after request = %+v", after)
	}
	if !strings.Contains(strings.Join(fake.calls, "\n"), "open "+macFilesAndFoldersURL) {
		t.Errorf("calls = %v", fake.calls)
	}
}

func TestMacFilesMissingFolderIgnored(t *testing.T) {
	t.Parallel()
	system, fake := fakeFolders(t, nil, "Bureau")
	options := Options{OS: "darwin", DataDir: t.TempDir(), ProbeFiles: true}
	if c := filesByID(system, options); c.Status != StatusOK {
		t.Fatalf("files = %+v", c)
	}
	if _, err := system.Request(context.Background(), CheckFiles, options); err != nil {
		t.Fatal(err)
	}
	for _, call := range fake.calls {
		if strings.HasPrefix(call, "open ") {
			t.Errorf("unexpected deep link when access is granted: %v", call)
		}
	}
}

func TestFilesCheckWithoutInjectedFoldersProbesNothing(t *testing.T) {
	t.Parallel()
	system := &System{Run: (&fakeRunner{}).run}
	if c := filesByID(system, Options{OS: "darwin", DataDir: t.TempDir(), ProbeFiles: true}); c.Status != StatusUnknown || c.CanRequest {
		t.Fatalf("files = %+v", c)
	}
}

const testExe = `C:\Program Files\PaieMaroc\PaieMaroc.exe`

func TestWindowsControlledFolderAccessBlocksApp(t *testing.T) {
	t.Parallel()
	system, fake := fakeFolders(t, nil, "")
	fake.outputs["powershell -NoProfile -NonInteractive -Command $p = Get-MpPreference"] = "1|C:\\Tools\\other.exe\r\n"
	fake.outputs["powershell -NoProfile -NonInteractive -Command Start-Process"] = ""
	options := Options{OS: "windows", DataDir: t.TempDir(), Executable: testExe}
	c := filesByID(system, options)
	if c.Status != StatusMissing || !c.CanRequest || c.ActionLabel != "Autoriser (UAC)" || !strings.Contains(c.Detail, "accès contrôlé") {
		t.Fatalf("files = %+v", c)
	}
	if _, err := system.Request(context.Background(), CheckFiles, options); err != nil {
		t.Fatal(err)
	}
	var elevated string
	for _, call := range fake.calls {
		if strings.Contains(call, "Start-Process") {
			elevated = call
		}
	}
	want := "Start-Process -FilePath powershell -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile -NonInteractive -Command " +
		"Add-MpPreference -ControlledFolderAccessAllowedApplications ''" + testExe + "'''"
	if !strings.HasSuffix(elevated, want) {
		t.Errorf("elevated command = %q, want suffix %q", elevated, want)
	}
}

func TestWindowsControlledFolderAccessAppAllowed(t *testing.T) {
	t.Parallel()
	system, fake := fakeFolders(t, nil, "")
	fake.outputs["powershell -NoProfile -NonInteractive -Command $p = Get-MpPreference"] = "1|c:\\program files\\paiemaroc\\PaieMaroc.exe|C:\\Tools\\other.exe\r\n"
	if c := filesByID(system, Options{OS: "windows", DataDir: t.TempDir(), Executable: testExe}); c.Status != StatusOK || c.CanRequest {
		t.Fatalf("files = %+v", c)
	}
}

func TestIsPermissionError(t *testing.T) {
	t.Parallel()
	for _, err := range []error{fs.ErrPermission, syscall.EPERM, syscall.EACCES, &fs.PathError{Op: "open", Path: "x", Err: syscall.EPERM}} {
		if !IsPermissionError(err) {
			t.Errorf("IsPermissionError(%v) = false", err)
		}
	}
	for _, err := range []error{nil, fs.ErrNotExist, errors.New("disk full")} {
		if IsPermissionError(err) {
			t.Errorf("IsPermissionError(%v) = true", err)
		}
	}
}

func TestMacFilesPassiveCheckNeverProbes(t *testing.T) {
	t.Parallel()
	probed := 0
	system := &System{
		Run:         (&fakeRunner{}).run,
		UserFolders: func() []Folder { return []Folder{{Name: "Documents", Path: t.TempDir()}} },
		ProbeWrite:  func(string) error { probed++; return nil },
	}
	options := Options{OS: "darwin", DataDir: t.TempDir()}
	c := filesByID(system, options)
	if probed != 0 || c.Status != StatusUnchecked || !c.CanRequest || c.ActionLabel != "Vérifier / Autoriser" {
		t.Fatalf("passive check probed=%d check=%+v", probed, c)
	}
	// An explicit request probes once and the result is then shown without probing.
	after, err := system.Request(context.Background(), CheckFiles, options)
	if err != nil {
		t.Fatal(err)
	}
	if probed != 1 || after.Status != StatusOK || !strings.Contains(after.Detail, "vérifié le") {
		t.Fatalf("after request probed=%d check=%+v", probed, after)
	}
	if c := filesByID(system, options); probed != 1 || c.Status != StatusOK {
		t.Fatalf("reload probed=%d check=%+v", probed, c)
	}
}
