// SPDX-License-Identifier: MIT

package sctest

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPKI(t *testing.T) {
	dir := t.TempDir()
	p, err := New(dir, "t")
	if err != nil {
		t.Fatal(err)
	}
	f, err := p.Valid("node")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(f.Cert, f.Key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	caPEM, err := os.ReadFile(p.CA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Errorf("not signed by the CA: %v", err)
	}
	expired, err := p.Issue("old", time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	if err != nil || expired.Cert == f.Cert {
		t.Fatalf("%v %v", expired, err)
	}
	// An expired CA certificate.
	old, err := NewValidity(dir, "old", time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	if err != nil || old.caCert.NotAfter.After(time.Now()) {
		t.Fatalf("%+v %v", old, err)
	}
	// Files that cannot be written.
	if _, err := New(filepath.Join(dir, "missing"), "x"); err == nil {
		t.Error("New in a missing directory")
	}
	p.Dir = filepath.Join(dir, "missing")
	if _, err := p.Valid("y"); err == nil {
		t.Error("Issue in a missing directory")
	}
}
