package main

// HTTPS for the local MCP server (Paramètres › MCP › HTTPS).
//
// Each installation makes its own small certificate authority the first time
// HTTPS is switched on: ECDSA P-256, « Radex Paie & RH – MCP local », valid
// 10 years, and name-constrained to localhost / 127.0.0.0/8 / ::1, so even a
// stolen CA key cannot sign a certificate for any real site. It signs the
// server certificate (127.0.0.1, ::1, localhost; 397 days, renewed 30 days
// before expiry while the app runs). The CA private key stays in the app's
// data folder with 0600 permissions: never in the database, never in a
// backup, never synced. Nothing is shared between installations.
//
// Trusting the CA is an explicit admin action (« Faire confiance ») that adds
// it to the CURRENT USER's trust store only; the OS asks for confirmation.
// Clients that ignore the OS store get the CA file instead (Node-based CLIs:
// NODE_EXTRA_CA_CERTS; the Claude Desktop bridge: RADEX_MCP_CA).

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // certificate thumbprint for the OS tools, not a signature
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	mcpCAName          = "Radex Paie & RH – MCP local"
	mcpCALifetime      = 10 * 365 * 24 * time.Hour
	mcpLeafLifetime    = 397 * 24 * time.Hour
	mcpLeafRenewBefore = 30 * 24 * time.Hour
	mcpTLSDirName      = "mcp-tls"
	mcpCACertFile      = "radex-mcp-ca.pem"
	mcpCAKeyFile       = "radex-mcp-ca.key"
	mcpLeafCertFile    = "server.pem"
	mcpLeafKeyFile     = "server.key"
	// mcpLegacyCACertFile keeps the public part of a replaced CA until it is
	// removed from the trust store (next « Faire confiance »).
	mcpLegacyCACertFile = "radex-mcp-ca.legacy.pem"
)

// mcpTrustStore adds or removes the CA in the current user's trust store.
// Tests use a fake: they never touch a real keychain or certificate store.
type mcpTrustStore interface {
	Install(ctx context.Context, caPath string, ca *x509.Certificate) error
	Remove(ctx context.Context, caPath string, ca *x509.Certificate) error
	// Trusted reports whether the OS accepts leaf (read-only check).
	Trusted(leaf *x509.Certificate) bool
}

// mcpCerts holds the installation's CA and the server certificate.
type mcpCerts struct {
	dir string
	now func() time.Time

	mu    sync.Mutex
	ca    *x509.Certificate
	caKey *ecdsa.PrivateKey
	leaf  *tls.Certificate
	leafX *x509.Certificate
}

func newMCPCerts(dir string, now func() time.Time) *mcpCerts {
	if now == nil {
		now = time.Now
	}
	return &mcpCerts{dir: dir, now: now}
}

func (c *mcpCerts) caPath() string { return filepath.Join(c.dir, mcpCACertFile) }

// writeSecretFile writes atomically with the given permissions.
func writeSecretFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func serialNumber() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
}

func encodeKey(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func decodeKey(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("clé PEM illisible")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("clé non ECDSA")
	}
	return key, nil
}

func decodeCert(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("certificat PEM illisible")
	}
	return x509.ParseCertificate(block.Bytes)
}

// legacyIPConstrainedCA reports a CA made before 0.5.35, whose name
// constraints include IP ranges. BoringSSL clients (Claude Code, Bun) refuse
// IP name constraints (UNSUPPORTED_CONSTRAINT_TYPE), so such a CA is replaced
// by one constrained to DNS « localhost » only.
func legacyIPConstrainedCA(ca *x509.Certificate) bool {
	return len(ca.PermittedIPRanges) > 0 || len(ca.ExcludedIPRanges) > 0
}

func (c *mcpCerts) legacyCAPath() string { return filepath.Join(c.dir, mcpLegacyCACertFile) }

// replaceLegacyCA keeps the old CA's public certificate (to remove it from the
// trust store later), deletes its key and makes a new CA. A CA whose key is
// gone can sign nothing more, even while it is still trusted.
func (c *mcpCerts) replaceLegacyCA(certPEM []byte) error {
	if err := writeSecretFile(c.legacyCAPath(), certPEM, 0o644); err != nil {
		return err
	}
	for _, name := range []string{mcpCAKeyFile, mcpCACertFile, mcpLeafCertFile, mcpLeafKeyFile} {
		if err := os.Remove(filepath.Join(c.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return c.createCA()
}

// legacyCA returns the replaced CA still waiting for removal from the trust
// store, or nil.
func (c *mcpCerts) legacyCA() *x509.Certificate {
	data, err := os.ReadFile(c.legacyCAPath())
	if err != nil {
		return nil
	}
	ca, err := decodeCert(data)
	if err != nil {
		return nil
	}
	return ca
}

// ensure loads the CA (making it only when neither of its files exists) and
// a valid server certificate (issued or renewed when needed).
func (c *mcpCerts) ensure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ca == nil {
		if err := c.loadOrCreateCA(); err != nil {
			return err
		}
	}
	return c.ensureLeafLocked()
}

func (c *mcpCerts) loadOrCreateCA() error {
	certPath, keyPath := c.caPath(), filepath.Join(c.dir, mcpCAKeyFile)
	certPEM, certErr := os.ReadFile(certPath)
	keyPEM, keyErr := os.ReadFile(keyPath)
	switch {
	case certErr == nil && keyErr == nil:
		ca, err := decodeCert(certPEM)
		if err != nil {
			return fmt.Errorf("certificat MCP %s : %w", certPath, err)
		}
		key, err := decodeKey(keyPEM)
		if err != nil {
			return fmt.Errorf("clé MCP %s : %w", keyPath, err)
		}
		if !c.now().Before(ca.NotAfter) {
			return fmt.Errorf("l'autorité MCP locale a expiré : supprimez le dossier %s puis réactivez HTTPS", c.dir)
		}
		if legacyIPConstrainedCA(ca) {
			return c.replaceLegacyCA(certPEM)
		}
		c.ca, c.caKey = ca, key
		return nil
	case errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist):
		return c.createCA()
	case certErr != nil && !errors.Is(certErr, os.ErrNotExist):
		return fmt.Errorf("certificat MCP illisible : %w", certErr)
	case keyErr != nil && !errors.Is(keyErr, os.ErrNotExist):
		return fmt.Errorf("clé MCP illisible : %w", keyErr)
	}
	return fmt.Errorf("autorité MCP incomplète dans %s : supprimez ce dossier puis réactivez HTTPS", c.dir)
}

func (c *mcpCerts) createCA() error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(c.dir, 0o700); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := serialNumber()
	if err != nil {
		return err
	}
	now := c.now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: mcpCAName, Organization: []string{"Radex Paie & RH"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(mcpCALifetime),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		// DNS « localhost » only: IP name constraints are refused by BoringSSL
		// clients (Claude Code). The server certificate's 127.0.0.1 / ::1
		// SANs are not DNS names, so they stay valid under this constraint.
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return err
	}
	// Key first: a certificate without its key is never left behind alone.
	if err := writeSecretFile(filepath.Join(c.dir, mcpCAKeyFile), keyPEM, 0o600); err != nil {
		return err
	}
	if err := writeSecretFile(c.caPath(), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return err
	}
	c.ca, c.caKey = ca, key
	c.leaf, c.leafX = nil, nil
	return nil
}

func (c *mcpCerts) leafValid(leaf *x509.Certificate) bool {
	if leaf == nil || c.ca == nil {
		return false
	}
	now := c.now()
	if now.Before(leaf.NotBefore) || leaf.NotAfter.Sub(now) < mcpLeafRenewBefore {
		return false
	}
	return leaf.CheckSignatureFrom(c.ca) == nil
}

func (c *mcpCerts) ensureLeafLocked() error {
	if c.leafValid(c.leafX) {
		return nil
	}
	certPath, keyPath := filepath.Join(c.dir, mcpLeafCertFile), filepath.Join(c.dir, mcpLeafKeyFile)
	if certPEM, err := os.ReadFile(certPath); err == nil {
		if keyPEM, err := os.ReadFile(keyPath); err == nil {
			if pair, err := tls.X509KeyPair(certPEM, keyPEM); err == nil {
				if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && c.leafValid(leaf) {
					pair.Leaf = leaf
					c.leaf, c.leafX = &pair, leaf
					return nil
				}
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := serialNumber()
	if err != nil {
		return err
	}
	now := c.now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "127.0.0.1", Organization: []string{"Radex Paie & RH"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(mcpLeafLifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, c.ca, &key.PublicKey, c.caKey)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return err
	}
	if err := writeSecretFile(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	if err := writeSecretFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return err
	}
	c.leaf = &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	c.leafX = leaf
	return nil
}

// getCertificate serves the server certificate, renewed when it nears expiry.
func (c *mcpCerts) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ca == nil {
		return nil, errors.New("mcp: autorité locale non chargée")
	}
	if err := c.ensureLeafLocked(); err != nil {
		return nil, err
	}
	return c.leaf, nil
}

func (c *mcpCerts) tlsConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: c.getCertificate}
}

// current returns the CA and server certificates (nil before ensure).
func (c *mcpCerts) current() (ca, leaf *x509.Certificate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ca, c.leafX
}

func certThumbprint(cert *x509.Certificate) string {
	sum := sha1.Sum(cert.Raw) //nolint:gosec // thumbprint used by security / certutil to name the certificate
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// systemTrustStore uses the OS tools; the OS itself asks the user to confirm.
type systemTrustStore struct{}

func (systemTrustStore) Trusted(leaf *x509.Certificate) bool {
	if leaf == nil {
		return false
	}
	// Roots nil: the platform verifier (macOS Security, Windows CryptoAPI),
	// which reads the user's trust settings without changing them.
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err == nil
}

// fillCertStatus adds the certificate state to the status. The CA is only
// read here, never made (that is SetMCPHTTPS's job).
func (svc *mcpService) fillCertStatus(status *MCPStatus, https bool) {
	svc.mu.Lock()
	var certs *mcpCerts
	if svc.certDir != "" {
		if _, err := os.Stat(filepath.Join(svc.certDir, mcpCACertFile)); err == nil || https {
			certs, _ = svc.certificatesLocked()
		}
	}
	trust := svc.trust
	svc.mu.Unlock()
	if certs == nil {
		return
	}
	ca, leaf := certs.current()
	status.CAPath = certs.caPath()
	if ca != nil && leaf != nil {
		// The CA's expiry: the server certificate renews itself.
		status.CertExpires = ca.NotAfter.UTC().Format(time.RFC3339)
		status.CertTrusted = trust != nil && trust.Trusted(leaf)
	}
}
