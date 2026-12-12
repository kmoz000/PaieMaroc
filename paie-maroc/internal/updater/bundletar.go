package updater

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// WriteTree writes a canonical tar of the directory root (a macOS .app
// bundle) to w. The same bytes come out for the same tree on any machine:
// entries are sorted, every entry is named "<rootName>/...", times are zero,
// owners empty, modes normalised (dirs 0755, files 0755 when any execute bit
// is set else 0644), symlinks kept as links, extended attributes (quarantine,
// Finder info) ignored. This is both the update payload and the patch base,
// so the client can hash what is installed and pick a patch.
func WriteTree(root, rootName string, w io.Writer) error {
	tw := tar.NewWriter(w)
	var paths []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return err
	}
	names := make(map[string]string, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := rootName
		if rel != "." {
			name = path.Join(rootName, filepath.ToSlash(rel))
		}
		names[p] = name
	}
	sort.Slice(paths, func(i, j int) bool { return names[paths[i]] < names[paths[j]] })
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		header := &tar.Header{Name: names[p], ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
		switch mode := info.Mode(); {
		case mode.IsDir():
			header.Typeflag, header.Name, header.Mode = tar.TypeDir, header.Name+"/", 0o755
		case mode&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			header.Typeflag, header.Linkname, header.Mode = tar.TypeSymlink, target, 0o777
		case mode.IsRegular():
			header.Typeflag, header.Size, header.Mode = tar.TypeReg, info.Size(), 0o644
			if mode&0o111 != 0 {
				header.Mode = 0o755
			}
		default:
			return fmt.Errorf("type de fichier non pris en charge: %s", p)
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if header.Typeflag == tar.TypeReg {
			file, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.CopyN(tw, file, info.Size())
			file.Close()
			if err != nil {
				return err
			}
		}
	}
	return tw.Close()
}

// HashTree returns the sha256 of WriteTree(root, rootName).
func HashTree(root, rootName string) (string, error) {
	hash := sha256.New()
	if err := WriteTree(root, rootName, hash); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// HashFile returns the sha256 of a file.
func HashFile(p string) (string, error) {
	file, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ExtractTree extracts a WriteTree archive whose entries all live under
// rootName into dest (which must not exist). Absolute paths, "..", links
// pointing outside the tree, entries below a symlink and unknown entry types
// are refused. Every write goes through os.Root, so even a chain of links
// that passes the lexical checks cannot reach outside dest.
func ExtractTree(r io.Reader, rootName, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s existe déjà", dest)
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	links := map[string]bool{}
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(header.Name, "/")
		if name != rootName && !strings.HasPrefix(name, rootName+"/") {
			return fmt.Errorf("entrée hors du paquet: %s", header.Name)
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(name, rootName), "/")
		if rel == "" {
			if header.Typeflag != tar.TypeDir {
				return fmt.Errorf("racine du paquet invalide: %s", header.Name)
			}
			continue
		}
		if path.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
			return fmt.Errorf("chemin refusé: %s", header.Name)
		}
		// Nothing may be created through a link (a -> ., a/b -> .., a/b/x).
		for parent := path.Dir(rel); parent != "."; parent = path.Dir(parent) {
			if links[parent] {
				return fmt.Errorf("entrée sous un lien symbolique: %s", header.Name)
			}
		}
		if links[rel] {
			return fmt.Errorf("entrée en double: %s", header.Name)
		}
		target := filepath.FromSlash(rel)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(target, 0o755); err != nil {
				return err
			}
			if err := root.Chmod(target, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink:
			resolved := path.Join(path.Dir(path.Join(rootName, rel)), header.Linkname)
			// Archive links always use "/"; a backslash or drive letter would be
			// read as one opaque name here but as a path on Windows.
			if path.IsAbs(header.Linkname) || strings.ContainsAny(header.Linkname, "\\:") || (resolved != rootName && !strings.HasPrefix(resolved, rootName+"/")) {
				return fmt.Errorf("lien symbolique hors du paquet: %s -> %s", header.Name, header.Linkname)
			}
			if err := root.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := root.Symlink(header.Linkname, target); err != nil {
				return err
			}
			links[rel] = true
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if header.Mode&0o111 != 0 {
				mode = 0o755
			}
			file, err := root.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(file, tr)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
			if err := root.Chmod(target, mode); err != nil {
				return err
			}
		default:
			return fmt.Errorf("type d'entrée refusé: %s", header.Name)
		}
	}
}
