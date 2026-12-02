// SPDX-License-Identifier: MIT

// Package sctest makes the credentials of BACnet/SC tests: a CA, and operational
// certificates signed directly by it (AB.7.4), written as PEM files.
package sctest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Files are the PEM files of one operational certificate.
type Files struct {
	Cert string
	Key  string
}

// PKI is a CA in a directory.
type PKI struct {
	Dir string
	// CA is the PEM file of the CA certificate.
	CA     string
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	serial int64
}

// New makes a CA whose certificate it writes to dir/name-ca.pem.
func New(dir, name string) (*PKI, error) {
	return NewValidity(dir, name, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
}

// NewValidity is New with the CA certificate valid from notBefore to notAfter: an
// expired CA certificate, for instance, whose operational certificates are still valid.
func NewValidity(dir, name string, notBefore, notAfter time.Time) (*PKI, error) {
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name + " CA"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, key, err := create(tmpl, nil, nil)
	if err != nil {
		return nil, err
	}
	cert, _ := x509.ParseCertificate(der) // what CreateCertificate made parses
	p := &PKI{Dir: dir, CA: filepath.Join(dir, name+"-ca.pem"), caCert: cert, caKey: key, serial: 1}
	return p, write(p.CA, "CERTIFICATE", der)
}

// create makes a key and a certificate of tmpl for it, signed by parent and its key, or
// self-signed when parent is nil.
func create(tmpl, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) ([]byte, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	return der, key, err
}

// Issue makes an operational certificate for name, signed by the CA, valid from
// notBefore to notAfter, and writes it and its key to dir/name.pem and dir/name.key.
func (p *PKI) Issue(name string, notBefore, notAfter time.Time) (Files, error) {
	p.serial++
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(p.serial),
		Subject:      pkix.Name{CommonName: name, Organization: []string{"bacnetctl tests"}},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:     []string{"localhost"},
	}
	der, key, err := create(tmpl, p.caCert, p.caKey)
	if err != nil {
		return Files{}, err
	}
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key) // an ECDSA key always marshals
	f := Files{Cert: filepath.Join(p.Dir, name+".pem"), Key: filepath.Join(p.Dir, name+".key")}
	if err := write(f.Cert, "CERTIFICATE", der); err != nil {
		return Files{}, err
	}
	return f, write(f.Key, "PRIVATE KEY", keyDER)
}

// Valid makes an operational certificate for name that is valid for a day.
func (p *PKI) Valid(name string) (Files, error) {
	return p.Issue(name, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
}

func write(path, typ string, der []byte) error {
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		return fmt.Errorf("sctest: %w", err)
	}
	return nil
}
