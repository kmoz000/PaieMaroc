//go:build !windows

package remembervault

// The file mode (0600 in a 0700 folder) is the protection on macOS and Linux.
func protect(plain []byte) ([]byte, error) { return append([]byte(nil), plain...), nil }

func unprotect(sealed []byte) ([]byte, error) { return sealed, nil }
