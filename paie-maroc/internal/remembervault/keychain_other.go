//go:build !darwin || !cgo

package remembervault

// SystemKeychain is nil outside macOS (or without cgo): the token is the
// file (DPAPI-sealed on Windows, mode 0600 elsewhere).
func SystemKeychain() Keychain { return nil }
