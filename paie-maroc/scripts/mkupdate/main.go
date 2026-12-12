// Command mkupdate builds Radex Paie & RH update payloads, binary patches and the
// signed manifest. It uses the same packages as the in-app updater
// (internal/updater and internal/updater/delta), so what CI produces is
// exactly what clients verify and apply.
//
//	mkupdate keygen
//	mkupdate tar      -app build/bin/RadexPaieRH.app -out PaieMaroc.app.tar
//	mkupdate release  -version 1.4.0 -platform windows-amd64 -payload RadexPaieRH.exe \
//	                  [-prev 1.3.0=old.exe.xz ...] -out dist
//	mkupdate manifest -version 1.4.0 -notes-file notes.txt -entries dist/entries -out manifest.json
//	mkupdate sign     -in manifest.json -out dist/stable/manifest.json   (key in $UPDATE_SIGNING_KEY)
//	mkupdate verify   -in dist/stable/manifest.json                      (embedded public key)
//	mkupdate resign   -in stable/manifest.json -out new.json [-expires-in 720h]  (refresh expiry)
//	mkupdate diff     -old a -new b -out a-b.pmdiff
//	mkupdate patch    -old a -patch a-b.pmdiff -out b
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater/delta"
	"github.com/ulikunitz/xz"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	commands := map[string]func([]string) error{
		"keygen": keygen, "tar": tarCmd, "release": release, "manifest": manifest,
		"sign": sign, "verify": verify, "resign": resign, "diff": diffCmd, "patch": patchCmd,
	}
	run, ok := commands[os.Args[1]]
	if !ok {
		usage()
	}
	if err := run(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "mkupdate:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: mkupdate keygen|tar|release|manifest|sign|verify|resign|diff|patch [flags]")
	os.Exit(2)
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// keygen prints a new signing seed (for the UPDATE_SIGNING_KEY secret) on
// stdout and the matching public key (for internal/updater/pubkey.go) on stderr.
func keygen([]string) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "public key:", base64.StdEncoding.EncodeToString(public))
	fmt.Println(base64.StdEncoding.EncodeToString(private.Seed()))
	return nil
}

func tarCmd(args []string) error {
	fs := flag.NewFlagSet("tar", flag.ExitOnError)
	app := fs.String("app", "", "path to the .app bundle (archived under updater.BundleRootName)")
	out := fs.String("out", "", "output tar")
	fs.Parse(args)
	if *app == "" || *out == "" {
		return errors.New("-app and -out are required")
	}
	return writeFile(*out, func(w io.Writer) error {
		return updater.WriteTree(*app, updater.BundleRootName, w)
	})
}

// Entry is one platform fragment produced by release.
type Entry struct {
	Platform string           `json:"platform"`
	Value    updater.Platform `json:"value"`
}

func release(args []string) error {
	fs := flag.NewFlagSet("release", flag.ExitOnError)
	version := fs.String("version", "", "release version x.y.z")
	platform := fs.String("platform", "", "windows-amd64 or darwin-universal")
	payload := fs.String("payload", "", "payload: signed RadexPaieRH.exe, or PaieMaroc.app.tar from `mkupdate tar`")
	out := fs.String("out", "dist", "output directory (mirrors the bucket layout)")
	var prev multiFlag
	fs.Var(&prev, "prev", "previous payload as version=path (raw or .xz); repeatable")
	fs.Parse(args)
	if _, err := updater.ParseVersion(*version); err != nil {
		return err
	}
	kind := map[string]string{updater.PlatformWindows: updater.KindExe, updater.PlatformMac: updater.KindAppTar}[*platform]
	if kind == "" {
		return fmt.Errorf("unknown platform %q", *platform)
	}
	newData, err := os.ReadFile(*payload)
	if err != nil {
		return err
	}
	dir := path.Join("releases", *version, *platform)
	if err := os.MkdirAll(filepath.Join(*out, filepath.FromSlash(dir)), 0o755); err != nil {
		return err
	}
	entry := updater.Platform{Kind: kind, Size: int64(len(newData)), SHA256: sum(newData)}

	// Object names in the update bucket: part of the update channel layout
	// (CI fetches older releases by these names to build patches), not shown
	// to users, so they keep their pre-rename names.
	fullName := map[string]string{updater.KindExe: "PaieMaroc.exe.xz", updater.KindAppTar: "PaieMaroc.app.tar.xz"}[kind]
	fullURL := path.Join(dir, fullName)
	full, err := compressTo(filepath.Join(*out, filepath.FromSlash(fullURL)), newData)
	if err != nil {
		return err
	}
	entry.Full = updater.Artifact{URL: fullURL, Size: full.size, SHA256: full.sha, Encoding: "xz"}

	for _, spec := range prev {
		from, file, ok := strings.Cut(spec, "=")
		if !ok {
			return fmt.Errorf("-prev %q: version=path expected", spec)
		}
		oldData, err := readMaybeXZ(file)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		fromSum := sum(oldData)
		if fromSum == entry.SHA256 {
			continue
		}
		var patch bytes.Buffer
		start := time.Now()
		if err := delta.Diff(oldData, newData, &patch); err != nil {
			return err
		}
		// Prove the patch before publishing it.
		var check bytes.Buffer
		if err := delta.Apply(bytes.NewReader(oldData), int64(len(oldData)), bytes.NewReader(patch.Bytes()), int64(patch.Len()), &check); err != nil {
			return fmt.Errorf("patch from %s: %w", from, err)
		}
		if sum(check.Bytes()) != entry.SHA256 {
			return fmt.Errorf("patch from %s does not reproduce the payload", from)
		}
		if patch.Len() >= int(full.size) {
			fmt.Fprintf(os.Stderr, "patch from %s (%d bytes) not smaller than full download, skipped\n", from, patch.Len())
			continue
		}
		patchURL := path.Join(dir, fmt.Sprintf("from-%s-%s.%s", from, fromSum[:12], delta.Format))
		if err := os.WriteFile(filepath.Join(*out, filepath.FromSlash(patchURL)), patch.Bytes(), 0o644); err != nil {
			return err
		}
		entry.Patches = append(entry.Patches, updater.Patch{
			FromSHA256: fromSum, Format: delta.Format, URL: patchURL, Size: int64(patch.Len()), SHA256: sum(patch.Bytes()),
		})
		fmt.Fprintf(os.Stderr, "%s: patch from %s = %d bytes (full %d, payload %d) in %s\n",
			*platform, from, patch.Len(), full.size, len(newData), time.Since(start).Round(time.Second))
	}
	entries := filepath.Join(*out, "entries")
	if err := os.MkdirAll(entries, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(Entry{Platform: *platform, Value: entry}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(entries, *platform+".json"), data, 0o644)
}

func manifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	version := fs.String("version", "", "release version")
	minVersion := fs.String("min-version", "", "oldest version allowed to self-update")
	notesFile := fs.String("notes-file", "", "release notes (French), plain text")
	downloadPage := fs.String("download-page", "", "page with the installers")
	date := fs.String("date", time.Now().UTC().Format("2006-01-02"), "release date")
	entries := fs.String("entries", "dist/entries", "directory of release fragments")
	linux := fs.Bool("linux-notice", true, "announce the release to Linux (notice only)")
	expiresIn := fs.Duration("expires-in", defaultExpiry, "signed validity; re-sign (mkupdate resign) before it ends")
	out := fs.String("out", "", "unsigned manifest output")
	fs.Parse(args)
	m := updater.Manifest{Schema: 1, Version: *version, ReleaseDate: *date, MinVersion: *minVersion,
		Expires:      time.Now().Add(*expiresIn).UTC().Format(time.RFC3339),
		DownloadPage: *downloadPage, Platforms: map[string]updater.Platform{}}
	if *notesFile != "" {
		notes, err := os.ReadFile(*notesFile)
		if err != nil {
			return err
		}
		m.Notes = strings.TrimSpace(string(notes))
	}
	files, err := filepath.Glob(filepath.Join(*entries, "*.json"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		var entry Entry
		if err := json.Unmarshal(data, &entry); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		m.Platforms[entry.Platform] = entry.Value
	}
	if *linux {
		m.Platforms[updater.PlatformLinux] = updater.Platform{}
	}
	if err := m.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*out, append(data, '\n'), 0o644)
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	in := fs.String("in", "", "unsigned manifest")
	out := fs.String("out", "", "signed envelope")
	fs.Parse(args)
	secret := os.Getenv("UPDATE_SIGNING_KEY")
	if secret == "" {
		return errors.New("UPDATE_SIGNING_KEY is not set")
	}
	key, err := updater.ParsePrivateKey(secret)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	envelope, err := updater.SignManifest(data, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(*out, append(envelope, '\n'), 0o644)
}

// verify checks an envelope against the public key compiled into the app
// (or -pubkey), so a mismatched signing secret fails the release.
func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	in := fs.String("in", "", "signed envelope")
	pub := fs.String("pubkey", updater.PublicKey, "base64 public key")
	fs.Parse(args)
	key, err := updater.ParsePublicKey(*pub)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	m, err := updater.VerifyManifest(data, key)
	if err != nil {
		return err
	}
	if err := m.CheckFresh(time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "manifest %s OK (%d platforms, expires %s)\n", m.Version, len(m.Platforms), m.Expires)
	return nil
}

// defaultExpiry is how long a signed manifest is trusted. Clients that see
// an expired manifest report "stale" instead of "up to date".
const defaultExpiry = 30 * 24 * time.Hour

// resign refreshes the expiry of a published manifest: it verifies the
// envelope with the embedded key (or -pubkey), sets a new expiry and signs
// again with $UPDATE_SIGNING_KEY. Nothing else changes.
func resign(args []string) error {
	fs := flag.NewFlagSet("resign", flag.ExitOnError)
	in := fs.String("in", "", "signed envelope (current stable/manifest.json)")
	out := fs.String("out", "", "new signed envelope")
	pub := fs.String("pubkey", updater.PublicKey, "base64 public key")
	expiresIn := fs.Duration("expires-in", defaultExpiry, "new validity")
	fs.Parse(args)
	key, err := updater.ParsePublicKey(*pub)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	m, err := updater.VerifyManifest(data, key) // expired is fine, forged is not
	if err != nil {
		return err
	}
	m.Expires = time.Now().Add(*expiresIn).UTC().Format(time.RFC3339)
	payload, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	unsigned := *out + ".unsigned"
	if err := os.WriteFile(unsigned, payload, 0o644); err != nil {
		return err
	}
	defer os.Remove(unsigned)
	return sign([]string{"-in", unsigned, "-out", *out})
}

func diffCmd(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	oldPath := fs.String("old", "", "old file")
	newPath := fs.String("new", "", "new file")
	out := fs.String("out", "", "patch output")
	fs.Parse(args)
	oldData, err := os.ReadFile(*oldPath)
	if err != nil {
		return err
	}
	newData, err := os.ReadFile(*newPath)
	if err != nil {
		return err
	}
	return writeFile(*out, func(w io.Writer) error { return delta.Diff(oldData, newData, w) })
}

func patchCmd(args []string) error {
	fs := flag.NewFlagSet("patch", flag.ExitOnError)
	oldPath := fs.String("old", "", "old file")
	patchPath := fs.String("patch", "", "patch")
	out := fs.String("out", "", "new file output")
	fs.Parse(args)
	old, err := os.Open(*oldPath)
	if err != nil {
		return err
	}
	defer old.Close()
	oldInfo, err := old.Stat()
	if err != nil {
		return err
	}
	patch, err := os.Open(*patchPath)
	if err != nil {
		return err
	}
	defer patch.Close()
	patchInfo, err := patch.Stat()
	if err != nil {
		return err
	}
	return writeFile(*out, func(w io.Writer) error {
		return delta.Apply(old, oldInfo.Size(), patch, patchInfo.Size(), w)
	})
}

type written struct {
	size int64
	sha  string
}

func compressTo(file string, data []byte) (written, error) {
	var result written
	err := writeFile(file, func(w io.Writer) error {
		hash := sha256.New()
		counter := &countWriter{w: io.MultiWriter(w, hash)}
		writer, err := xz.WriterConfig{DictCap: 8 << 20, CheckSum: xz.CRC32}.NewWriter(counter)
		if err != nil {
			return err
		}
		if _, err := writer.Write(data); err != nil {
			return err
		}
		if err := writer.Close(); err != nil {
			return err
		}
		result = written{size: counter.n, sha: hex.EncodeToString(hash.Sum(nil))}
		return nil
	})
	return result, err
}

func readMaybeXZ(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte{0xFD, '7', 'z', 'X', 'Z', 0x00}) {
		return data, nil
	}
	reader, err := xz.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(reader)
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func writeFile(file string, produce func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	temp := file + ".tmp"
	out, err := os.Create(temp)
	if err != nil {
		return err
	}
	err = produce(out)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(temp)
		return err
	}
	return os.Rename(temp, file)
}

func sum(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
