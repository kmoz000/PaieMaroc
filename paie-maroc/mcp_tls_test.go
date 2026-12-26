package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeTrust stands in for the OS trust store: tests never touch a keychain.
type fakeTrust struct {
	installed map[string]bool
	calls     int
}

func (f *fakeTrust) Install(_ context.Context, _ string, ca *x509.Certificate) error {
	f.calls++
	if f.installed == nil {
		f.installed = map[string]bool{}
	}
	f.installed[certThumbprint(ca)] = true
	return nil
}

func (f *fakeTrust) Remove(_ context.Context, _ string, ca *x509.Certificate) error {
	f.calls++
	delete(f.installed, certThumbprint(ca))
	return nil
}

func (f *fakeTrust) Trusted(leaf *x509.Certificate) bool {
	return leaf != nil && len(f.installed) > 0
}

func caPool(t *testing.T, certs *mcpCerts) *x509.CertPool {
	t.Helper()
	data, err := os.ReadFile(certs.caPath())
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		t.Fatal("CA PEM illisible")
	}
	return pool
}

func TestMCPCertificatesGeneration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), mcpTLSDirName)
	certs := newMCPCerts(dir, nil)
	if err := certs.ensure(); err != nil {
		t.Fatal(err)
	}
	ca, leaf := certs.current()
	if !ca.IsCA || !ca.MaxPathLenZero || ca.Subject.CommonName != mcpCAName {
		t.Fatalf("CA: %+v", ca.Subject)
	}
	if _, ok := ca.PublicKey.(*ecdsa.PublicKey); !ok || ca.PublicKey.(*ecdsa.PublicKey).Curve != elliptic.P256() {
		t.Fatal("CA non ECDSA P-256")
	}
	if life := ca.NotAfter.Sub(ca.NotBefore); life < 9*365*24*time.Hour {
		t.Fatalf("CA trop courte: %v", life)
	}
	// DNS « localhost » only: BoringSSL clients (Claude Code) refuse IP name constraints.
	if !ca.PermittedDNSDomainsCritical || len(ca.PermittedDNSDomains) != 1 || len(ca.PermittedIPRanges) != 0 {
		t.Fatal("contraintes de nom attendues : DNS localhost uniquement")
	}
	if life := leaf.NotAfter.Sub(leaf.NotBefore); life > 398*24*time.Hour {
		t.Fatalf("certificat serveur trop long: %v", life)
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatal("EKU serverAuth absent")
	}
	pool := caPool(t, certs)
	for _, name := range []string{"127.0.0.1", "::1", "localhost"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: name}); err != nil {
			t.Errorf("SAN %s: %v", name, err)
		}
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "example.com"}); err == nil {
		t.Error("example.com accepté")
	}
	// Even with the CA key, a certificate for a real site does not verify.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	forged := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "example.com"}, DNSNames: []string{"example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, forged, certs.ca, &key.PublicKey, certs.caKey)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(der)
	if _, err := parsed.Verify(x509.VerifyOptions{Roots: pool, DNSName: "example.com"}); err == nil {
		t.Fatal("la CA locale signe example.com")
	}

	// Permissions: folder 0700, private keys 0600.
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, mcpCAKeyFile): 0o600, filepath.Join(dir, mcpLeafKeyFile): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != want { // Windows: ACLs, no mode bits
			t.Errorf("%s: %v, attendu %v", filepath.Base(path), info.Mode().Perm(), want)
		}
	}

	// A second load reuses the same CA and server certificate.
	again := newMCPCerts(dir, nil)
	if err := again.ensure(); err != nil {
		t.Fatal(err)
	}
	ca2, leaf2 := again.current()
	if !ca2.Equal(ca) || !leaf2.Equal(leaf) {
		t.Fatal("CA ou certificat régénéré au rechargement")
	}
}

func TestMCPCertificatesRenewal(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	certs := newMCPCerts(dir, func() time.Time { return now })
	if err := certs.ensure(); err != nil {
		t.Fatal(err)
	}
	ca, first := certs.current()
	now = now.Add(370 * 24 * time.Hour) // 27 days left: renewed on the next handshake
	served, err := certs.getCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	if served.Leaf.Equal(first) || !served.Leaf.NotAfter.After(first.NotAfter) {
		t.Fatal("certificat serveur non renouvelé")
	}
	if ca2, _ := certs.current(); !ca2.Equal(ca) {
		t.Fatal("CA changée au renouvellement")
	}
}

func TestMCPCertificatesNeverOverwriteOnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, mcpCACertFile), []byte("pas un certificat"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := newMCPCerts(dir, nil).ensure(); err == nil {
		t.Fatal("CA illisible remplacée")
	}
	if _, err := os.Stat(filepath.Join(dir, mcpCAKeyFile)); err == nil {
		t.Fatal("clé écrite à côté d'un certificat illisible")
	}
}

func TestMCPTLSHandshake(t *testing.T) {
	certs := newMCPCerts(t.TempDir(), nil)
	if err := certs.ensure(); err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp4", "127.0.0.1:0", certs.tlsConfig())
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	url := "https://" + listener.Addr().String() + "/"

	trusting := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: caPool(t, certs)}}}
	resp, err := trusting.Get(url)
	if err != nil {
		t.Fatalf("client qui fait confiance à la CA: %v", err)
	}
	if resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 {
		t.Fatal("TLS < 1.2")
	}
	resp.Body.Close()

	stranger := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool()}}}
	if resp, err := stranger.Get(url); err == nil {
		resp.Body.Close()
		t.Fatal("client sans la CA accepté")
	}
	old := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: caPool(t, certs), MaxVersion: tls.VersionTLS11}}}
	if resp, err := old.Get(url); err == nil {
		resp.Body.Close()
		t.Fatal("TLS 1.1 accepté")
	}
	// Plain HTTP on the TLS port is refused.
	if resp, err := http.Get("http://" + listener.Addr().String() + "/"); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("HTTP en clair: %d", resp.StatusCode)
		}
	}
}

func TestMCPBridgeTransportPinsCA(t *testing.T) {
	certs := newMCPCerts(t.TempDir(), nil)
	if err := certs.ensure(); err != nil {
		t.Fatal(err)
	}
	endpoint, transport, err := mcpBridgeTransport(47811, certs.caPath())
	if err != nil || endpoint != "https://127.0.0.1:47811/mcp" {
		t.Fatalf("%s %v", endpoint, err)
	}
	if transport.(*http.Transport).TLSClientConfig.RootCAs == nil {
		t.Fatal("CA non épinglée")
	}
	if endpoint, _, _ := mcpBridgeTransport(47811, ""); endpoint != "http://127.0.0.1:47811/mcp" {
		t.Fatal(endpoint)
	}
	if _, _, err := mcpBridgeTransport(47811, filepath.Join(t.TempDir(), "absent.pem")); err == nil {
		t.Fatal("CA absente acceptée")
	}
}

// A CA made before 0.5.35 (IP name constraints) is replaced at load: its
// public part is kept for removal from the trust store, its key is deleted.
func TestMCPLegacyIPConstrainedCAIsReplaced(t *testing.T) {
	dir := filepath.Join(t.TempDir(), mcpTLSDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	legacy := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: mcpCAName},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true,
		MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign, PermittedDNSDomainsCritical: true, PermittedDNSDomains: []string{"localhost"},
		PermittedIPRanges: []*net.IPNet{{IP: net.IPv4(127, 0, 0, 0).To4(), Mask: net.CIDRMask(8, 32)}}}
	der, err := x509.CreateCertificate(rand.Reader, legacy, legacy, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, _ := encodeKey(key)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(dir, mcpCAKeyFile), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, mcpCACertFile), certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	certs := newMCPCerts(dir, nil)
	if err := certs.ensure(); err != nil {
		t.Fatal(err)
	}
	ca, _ := certs.current()
	if len(ca.PermittedIPRanges) != 0 || ca.SerialNumber.Cmp(big.NewInt(9)) == 0 {
		t.Fatal("l'ancienne autorité à contraintes IP n'a pas été remplacée")
	}
	old := certs.legacyCA()
	if old == nil || old.SerialNumber.Cmp(big.NewInt(9)) != 0 {
		t.Fatal("certificat public de l'ancienne autorité non conservé pour retrait")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, mcpCAKeyFile)); bytes.Equal(data, keyPEM) {
		t.Fatal("la clé de l'ancienne autorité est encore présente")
	}
	// A second load keeps the new CA.
	again := newMCPCerts(dir, nil)
	if err := again.ensure(); err != nil {
		t.Fatal(err)
	}
	if ca2, _ := again.current(); ca2.SerialNumber.Cmp(ca.SerialNumber) != 0 {
		t.Fatal("nouvelle autorité recréée au chargement suivant")
	}
}
