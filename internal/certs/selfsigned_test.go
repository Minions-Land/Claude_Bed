package certs

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateAndLoad(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")

	if err := Generate(certPath, keyPath, []string{"bridge.local", "192.168.1.42"}); err != nil {
		t.Fatalf("generate: %v", err)
	}

	data, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("cert is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cert.DNSNames) == 0 || cert.DNSNames[0] != "bridge.local" {
		t.Errorf("expected SAN bridge.local, got %v", cert.DNSNames)
	}
	if len(cert.IPAddresses) == 0 {
		t.Errorf("expected IP SAN")
	}

	fp, err := Fingerprint(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(fp) != 64 {
		t.Errorf("expected 64-char hex SHA-256, got %d chars: %q", len(fp), fp)
	}
}
