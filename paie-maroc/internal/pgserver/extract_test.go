package pgserver

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ulikunitz/xz"
)

func writeTxz(t *testing.T, entries map[string]string, links map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	xw, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(xw)
	for name, body := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	for name, target := range links {
		if err := tw.WriteHeader(&tar.Header{Name: name, Linkname: target, Typeflag: tar.TypeSymlink}); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	xw.Close()
	path := filepath.Join(t.TempDir(), "pg.txz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallBinariesExtractsOnce(t *testing.T) {
	archive := writeTxz(t, binEntries(), nil)
	root := t.TempDir()
	bin, err := InstallBinaries(archive, root)
	if err != nil {
		t.Fatal(err)
	}
	if bin != filepath.Join(root, "postgres-"+Version, "bin") {
		t.Fatalf("bin = %s", bin)
	}
	os.Remove(archive) // second call must not need the archive
	if again, err := InstallBinaries(archive, root); err != nil || again != bin {
		t.Fatalf("second install = %s, %v", again, err)
	}
}

func binEntries() map[string]string {
	return map[string]string{"bin/" + exeName("postgres"): "MZx", "bin/" + exeName("pg_ctl"): "MZx", "bin/" + exeName("initdb"): "MZx", "share/a.sql": "y"}
}

// Binaries quarantined by an antivirus (file removed) are extracted again,
// the damaged folder kept aside; an interrupted extraction is cleaned.
func TestQuarantinedBinariesAreExtractedAgain(t *testing.T) {
	archive := writeTxz(t, binEntries(), nil)
	root := t.TempDir()
	fake := &fakeOS{}
	server := &Server{cfg: Config{Root: root, Journal: fake.note, FreeSpace: func(string) (uint64, error) { return 1 << 40, nil }}}
	bin, err := installBinaries(archive, root, server)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "postgres-partial-77"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(bin, exeName("postgres"))); err != nil {
		t.Fatal(err)
	}
	if again, err := installBinaries(archive, root, server); err != nil || again != bin {
		t.Fatalf("réextraction: %s %v", again, err)
	}
	if verifyBinaries(bin) != nil || !fake.journaled("nouvelle extraction") || !fake.journaled("interrompue supprimée") {
		t.Fatalf("journal: %v", fake.journal)
	}
	if matches, _ := filepath.Glob(filepath.Join(root, "postgres-partial-*")); len(matches) != 0 {
		t.Fatalf("extractions interrompues restantes: %v", matches)
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	for name, archive := range map[string]string{
		"dotdot file": writeTxz(t, map[string]string{"../evil": "x"}, nil),
		"abs symlink": writeTxz(t, nil, map[string]string{"bin/x": "/etc/passwd"}),
		"up symlink":  writeTxz(t, nil, map[string]string{"bin/y": "../../z"}),
	} {
		if err := extractTxz(archive, filepath.Join(t.TempDir(), "out"), nil); err == nil {
			t.Errorf("%s: extraction accepted", name)
		}
	}
}

// The MSIX package folder (read-only, under WindowsApps) has the same
// layout as the NSIS install: postgres\<archive> next to PaieMaroc.exe.
func TestFindArchiveInPackageLayout(t *testing.T) {
	pkg := filepath.Join(t.TempDir(), "WindowsApps", "PaieMaroc_1.2.3.0_x64__abc")
	name := ArchiveName("windows", "amd64")
	if got := findArchiveNear(pkg, name); got != "" {
		t.Fatalf("archive found in an empty package: %s", got)
	}
	archive := filepath.Join(pkg, "postgres", name)
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("txz"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(archive), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(archive), 0o755) })
	if got := findArchiveNear(pkg, name); got != archive {
		t.Fatalf("findArchiveNear = %q, want %q", got, archive)
	}
}
