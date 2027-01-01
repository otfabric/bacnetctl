// SPDX-License-Identifier: MIT

package bac

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/errs"
	"github.com/otfabric/bacnetctl/internal/sctest"
	"github.com/otfabric/bacnetctl/internal/types"
	"github.com/otfabric/go-bacnet/bip"
	"github.com/otfabric/go-bacnet/sc"
)

const (
	hubUUID  = "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f"
	nodeUUID = "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa"
	srvUUID  = "3c2b1a09-8765-4321-8fed-cba987654321"
)

func errCode(err error) string {
	if e, ok := errs.As(err); ok {
		return e.Code
	}
	return ""
}

func TestParseVMAC(t *testing.T) {
	v, err := ParseVMAC(" VMAC:024F738FB4B3 ")
	if err != nil || VMACText(v) != "vmac:024f738fb4b3" {
		t.Fatalf("%v %v", v, err)
	}
	for _, bad := range []string{"024f738fb4b3", "vmac:024f738fb4", "vmac:zz4f738fb4b3", "vmac:000000000000", "vmac:ffffffffffff", "vmac:"} {
		if _, err := ParseVMAC(bad); err == nil {
			t.Errorf("ParseVMAC(%q) succeeded", bad)
		}
	}
	if err := checkAddress("vmac:024f738fb4b3", true); err != nil {
		t.Error(err)
	}
	if err := checkAddress("10.0.0.1", true); err == nil {
		t.Error("an IP address over BACnet/SC")
	}
	if err := checkAddress("vmac:024f738fb4b3", false); err == nil || !strings.Contains(err.Error(), "--sc-hub") {
		t.Errorf("a VMAC over BACnet/IP: %v", err)
	}
	if err := checkAddress("10.0.0.1:47809", false); err != nil {
		t.Error(err)
	}
	ep, err := resolveAddress(t.Context(), "vmac:024f738fb4b3", true)
	if got, ok := sc.VMACOf(ep); err != nil || !ok || got != v {
		t.Errorf("resolve: %v %v", ep, err)
	}
	if _, err := resolveAddress(t.Context(), "vmac:00", true); errCode(err) != errs.CodeInvalidAddress {
		t.Errorf("resolve a bad VMAC: %v", err)
	}
	if _, err := resolveAddress(t.Context(), "vmac:024f738fb4b3", false); errCode(err) != errs.CodeInvalidAddress {
		t.Errorf("resolve a VMAC over BACnet/IP: %v", err)
	}
	if ep, err := resolveAddress(t.Context(), "127.0.0.1", false); err != nil || ep.String() != "127.0.0.1:47808" {
		t.Errorf("resolve over BACnet/IP: %v %v", ep, err)
	}
	if got := addrText(v.Endpoint(), true); got != "vmac:024f738fb4b3" {
		t.Errorf("addrText: %s", got)
	}
	if got := addrText(bip.Endpoint{}, true); got != (bip.Endpoint{}).String() {
		t.Errorf("addrText of no endpoint: %s", got)
	}
	s := &Session{Hub: &sc.ConnInfo{}}
	if !s.SC() || s.Addr(v.Endpoint()) != "vmac:024f738fb4b3" || s.TargetText(EndpointTarget(v.Endpoint())) != "vmac:024f738fb4b3" {
		t.Error("session over BACnet/SC")
	}
}

func TestDeviceUUID(t *testing.T) {
	for _, in := range []string{nodeUUID, strings.ReplaceAll(nodeUUID, "-", ""), " " + strings.ToUpper(nodeUUID) + " "} {
		u, err := ParseDeviceUUID(in)
		if err != nil || u.String() != nodeUUID {
			t.Errorf("%q: %v %v", in, u, err)
		}
	}
	for _, bad := range []string{"", "6f1c2d3e", "00000000-0000-0000-0000-000000000000", "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fz", "6f1c2d3e4-f50-4172-8394-a5b6c7d8e9fa"} {
		if _, err := ParseDeviceUUID(bad); err == nil {
			t.Errorf("ParseDeviceUUID(%q) succeeded", bad)
		}
	}
	u, err := NewDeviceUUID(bytes.NewReader(bytes.Repeat([]byte{0xFF}, 16)))
	if err != nil || u.String() != "ffffffff-ffff-4fff-bfff-ffffffffffff" {
		t.Errorf("version and variant: %v %v", u, err)
	}
	if _, err := NewDeviceUUID(bytes.NewReader(nil)); err == nil {
		t.Error("no randomness")
	}
	r, err := SCUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseDeviceUUID(r.UUID); err != nil || r.UUID[14] != '4' {
		t.Errorf("sc uuid: %v %v", r.UUID, err)
	}
}

// creds is a CA and the credentials of a hub, a node and a server signed by it.
type creds struct {
	pki                   *sctest.PKI
	hub, node, srv, other sctest.Files
	otherCA               string
}

func newCreds(t *testing.T) *creds {
	t.Helper()
	dir := t.TempDir()
	p, err := sctest.New(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	c := &creds{pki: p}
	for name, f := range map[string]*sctest.Files{"hub": &c.hub, "node": &c.node, "server": &c.srv} {
		if *f, err = p.Valid(name); err != nil {
			t.Fatal(err)
		}
	}
	o, err := sctest.New(dir, "other")
	if err != nil {
		t.Fatal(err)
	}
	if c.other, err = o.Valid("stranger"); err != nil {
		t.Fatal(err)
	}
	c.otherCA = o.CA
	return c
}

func (c *creds) credentials(f sctest.Files, uuid string) config.SCCredentials {
	return config.SCCredentials{TLSCert: f.Cert, TLSKey: f.Key, TLSCA: c.pki.CA, SCUUID: uuid}
}

func (c *creds) nodeAt(hub string) config.SCConfig {
	return config.SCConfig{SCHub: hub, SCConnectWait: 5000, SCCredentials: c.credentials(c.node, nodeUUID)}
}

func TestCheckSCNode(t *testing.T) {
	c := newCreds(t)
	good := c.nodeAt("wss://127.0.0.1:4443/")
	if err := CheckSCNode(&good); err != nil {
		t.Fatal(err)
	}
	if err := CheckSCNode(&config.SCConfig{}); err != nil {
		t.Errorf("no BACnet/SC: %v", err)
	}
	for name, mutate := range map[string]func(*config.SCConfig){
		"failover alone":  func(s *config.SCConfig) { s.SCHub = ""; s.SCFailoverHub = "wss://h/" },
		"http":            func(s *config.SCConfig) { s.SCHub = "https://127.0.0.1/" },
		"no host":         func(s *config.SCConfig) { s.SCHub = "wss:///x" },
		"user":            func(s *config.SCConfig) { s.SCHub = "wss://u:p@h/" },
		"bad failover":    func(s *config.SCConfig) { s.SCFailoverHub = "ws://h/" },
		"no certificate":  func(s *config.SCConfig) { s.TLSCert = "" },
		"no key":          func(s *config.SCConfig) { s.TLSKey = " " },
		"no CA":           func(s *config.SCConfig) { s.TLSCA = "" },
		"no uuid":         func(s *config.SCConfig) { s.SCUUID = "" },
		"bad uuid":        func(s *config.SCConfig) { s.SCUUID = "x" },
		"unparsable URI":  func(s *config.SCConfig) { s.SCHub = "wss://h:%zz/" },
		"failover scheme": func(s *config.SCConfig) { s.SCFailoverHub = "wss://" },
	} {
		cfg := good
		mutate(&cfg)
		if err := CheckSCNode(&cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	sock := config.SocketConfig{SCConfig: good, BBMD: "10.0.0.1"}
	if err := CheckSocket(&sock); err == nil || !strings.Contains(err.Error(), "--bbmd") {
		t.Errorf("--bbmd over BACnet/SC: %v", err)
	}
	sock = config.SocketConfig{SCConfig: good, Interface: "lo0"}
	if err := CheckSocket(&sock); err == nil || !strings.Contains(err.Error(), "--interface") {
		t.Errorf("--interface over BACnet/SC: %v", err)
	}
	conn := config.ConnConfig{SocketConfig: config.SocketConfig{SCConfig: good}, Device: "10.0.0.1"}
	if err := CheckConn(&conn); err == nil {
		t.Error("an IP device over BACnet/SC")
	}
	conn.Device = "vmac:024f738fb4b3"
	if err := CheckConn(&conn); err != nil {
		t.Error(err)
	}
	table := config.BBMDTableConfig{SocketConfig: config.SocketConfig{SCConfig: good}, Device: "10.0.0.1"}
	if err := CheckBBMDTable(&table); err == nil || !strings.Contains(err.Error(), "BACnet/SC") {
		t.Errorf("bbmd over BACnet/SC: %v", err)
	}
	if err := CheckSCConnect(&config.SCConnectConfig{}); err == nil {
		t.Error("sc connect without a hub")
	}
	if _, err := SCConnect(t.Context(), &config.SCConnectConfig{}, nil); errCode(err) != errs.CodeInvalidInput {
		t.Errorf("SCConnect without a hub: %v", err)
	}
	srv := config.ServerRunConfig{MaxAPDU: DefaultServerMaxAPDU, SCConfig: good}
	if err := CheckServer(&srv, ""); err != nil {
		t.Error(err)
	}
	for _, mutate := range []func(*config.ServerRunConfig){
		func(s *config.ServerRunConfig) { s.Listen = "127.0.0.1" },
		func(s *config.ServerRunConfig) { s.Port = "0" },
		func(s *config.ServerRunConfig) { s.Interface = "lo0" },
		func(s *config.ServerRunConfig) { s.BBMD = true },
		func(s *config.ServerRunConfig) { s.SCUUID = "" },
	} {
		cfg := srv
		mutate(&cfg)
		if err := CheckServer(&cfg, ""); err == nil {
			t.Errorf("server run over BACnet/SC accepted %+v", cfg)
		}
	}
}

func TestLoadSCTLS(t *testing.T) {
	c := newCreds(t)
	good := c.credentials(c.node, nodeUUID)
	base, verify, err := LoadSCTLS(&good)
	if err != nil || len(base.Certificates) != 1 || base.RootCAs != nil || len(verify.Issuers) != 1 ||
		verify.Issuers[0].Subject.CommonName != "test CA" || verify.Mode != sc.BACnetSCValidation {
		t.Fatalf("%v %+v %v", base, verify, err)
	}
	if _, err := sc.TLSConfigWith(base, verify); err != nil {
		t.Fatalf("TLSConfigWith: %v", err)
	}
	strict := good
	strict.SCStrictX509 = true
	if _, verify, err := LoadSCTLS(&strict); err != nil || verify.Mode != sc.StrictX509Validation {
		t.Fatalf("--sc-strict-x509: %+v %v", verify, err)
	}
	// A bundle: every certificate is an issuer, other PEM blocks are skipped.
	tmp := t.TempDir()
	write := func(name string, parts ...[]byte) string {
		t.Helper()
		path := filepath.Join(tmp, name)
		if err := os.WriteFile(path, bytes.Join(parts, nil), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	keyPEM := read(c.node.Key)
	bundle := good
	bundle.TLSCA = write("bundle.pem", read(c.pki.CA), keyPEM, read(c.otherCA))
	if _, verify, err := LoadSCTLS(&bundle); err != nil || len(verify.Issuers) != 2 || verify.Issuers[1].Subject.CommonName != "other CA" {
		t.Fatalf("bundle: %+v %v", verify, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.pem")
	notPEM := write("x.pem", []byte("not PEM"))
	empty := write("empty.pem")
	keyOnly := write("key-only.pem", keyPEM)
	broken := write("broken.pem", read(c.pki.CA), []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"))
	for name, tc := range map[string]struct {
		mutate func(*config.SCCredentials)
		code   string
	}{
		"no certificate file":      {func(s *config.SCCredentials) { s.TLSCert = missing }, errs.CodeInputFileOpenFailed},
		"no key file":              {func(s *config.SCCredentials) { s.TLSKey = missing }, errs.CodeInputFileOpenFailed},
		"no CA file":               {func(s *config.SCCredentials) { s.TLSCA = missing }, errs.CodeInputFileOpenFailed},
		"wrong key":                {func(s *config.SCCredentials) { s.TLSKey = c.hub.Key }, errs.CodeInvalidConfig},
		"CA not PEM":               {func(s *config.SCCredentials) { s.TLSCA = notPEM }, errs.CodeInvalidConfig},
		"CA empty":                 {func(s *config.SCCredentials) { s.TLSCA = empty }, errs.CodeInvalidConfig},
		"CA without a certificate": {func(s *config.SCCredentials) { s.TLSCA = keyOnly }, errs.CodeInvalidConfig},
		"CA does not parse":        {func(s *config.SCCredentials) { s.TLSCA = broken }, errs.CodeInvalidConfig},
	} {
		cfg := good
		tc.mutate(&cfg)
		_, _, err := LoadSCTLS(&cfg)
		if errCode(err) != tc.code {
			t.Errorf("%s: %v", name, err)
		}
		if tc.code == errs.CodeInvalidConfig && strings.Contains(name, "CA") && !strings.Contains(err.Error(), "--tls-ca "+cfg.TLSCA) {
			t.Errorf("%s: the error does not name --tls-ca and the file: %v", name, err)
		}
		if name == "CA does not parse" && !strings.Contains(err.Error(), "certificate 2 does not parse") {
			t.Errorf("%s: %v", name, err)
		}
		// The error names the files, never what is in them.
		if key, _ := os.ReadFile(c.node.Key); err != nil && strings.Contains(err.Error(), string(key)) {
			t.Errorf("%s: the key is in the error", name)
		}
	}
}

func TestSCConnectError(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code string
	}{
		"certificate":   {fmt.Errorf("x: %w", sc.ErrPeerCertificate), errs.CodeSCPeerCertificate},
		"TLS version":   {sc.ErrTLSVersion, errs.CodeSCPeerCertificate},
		"NAK":           {&sc.NAKError{For: 6, Class: sc.ErrorClassCommunication, Code: sc.ErrorCodeNodeDuplicateVMAC}, errs.CodeSCRefused},
		"alert":         {tls.AlertError(42), errs.CodeSCRefused},
		"remote error":  {&net.OpError{Op: "remote error", Err: errors.New("tls: bad certificate")}, errs.CodeSCRefused},
		"refused":       {syscallRefused(), errs.CodeSCConnectFailed},
		"no answer":     {nil, errs.CodeSCConnectFailed},
		"connect wait":  {sc.ErrConnectWait, errs.CodeSCConnectFailed},
		"hub closed it": {io.EOF, errs.CodeSCConnectFailed},
	} {
		e := scConnectError("wss://h/", time.Second, tc.err)
		if e.Code != tc.code || errs.ExitCodeForKind(e.Kind) != 4 || !strings.Contains(e.Message, "wss://h/") {
			t.Errorf("%s: %+v", name, e)
		}
	}
	if got := SCConnectWait(0); got != DefaultSCConnectWait {
		t.Errorf("default connect wait %v", got)
	}
	if got := SCConnectWait(250); got != 250*time.Millisecond {
		t.Errorf("connect wait %v", got)
	}
}

func syscallRefused() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
}

func TestSCPeer(t *testing.T) {
	v := sc.VMAC{0x02, 1, 2, 3, 4, 5}
	u, _ := ParseDeviceUUID(hubUUID)
	cert := &x509.Certificate{Raw: []byte{1, 2, 3}, NotAfter: time.Date(2030, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))}
	p := SCPeer(sc.ConnInfo{PeerVMAC: v, PeerUUID: u, RemoteAddr: "127.0.0.1:1", PeerCertificate: cert,
		PeerCapabilities: sc.Capabilities{Hello: true, IdentityRelay: true}}, true)
	if p.VMAC != "vmac:020102030405" || p.DeviceUUID != hubUUID || p.RemoteAddress != "127.0.0.1:1" ||
		p.Capabilities == nil || !p.Capabilities.Hello || !p.Capabilities.IdentityRelay ||
		p.Certificate == nil || p.Certificate.NotAfter != "2030-01-02T02:04:05Z" || len(p.Certificate.SHA256) != 64 {
		t.Errorf("%+v %+v", p, p.Certificate)
	}
	if p := SCPeer(sc.ConnInfo{}, false); p.VMAC != "" || p.DeviceUUID != "" || p.Capabilities != nil || p.Certificate != nil {
		t.Errorf("unknown peer: %+v", p)
	}
}

// hubRun is a hub function of HubRun that runs in the background.
type hubRun struct {
	records chan *types.SCHubRecord
	cancel  context.CancelFunc
	done    chan struct{}
	summary types.SCHubSummary
	err     error
	uri     string
}

func runHub(t *testing.T, c *creds, mods ...func(*config.SCHubRunConfig)) *hubRun {
	t.Helper()
	cfg := config.SCHubRunConfig{SCCredentials: c.credentials(c.hub, hubUUID)}
	for _, m := range mods {
		m(&cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &hubRun{records: make(chan *types.SCHubRecord, 64), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(h.done)
		h.summary, h.err = HubRun(ctx, &cfg, io.Discard, func(r *types.SCHubRecord) error {
			h.records <- r
			return nil
		})
	}()
	t.Cleanup(func() { h.stop(t) })
	r := h.next(t)
	if r.Event != types.SCHubListening || !strings.HasPrefix(r.Address, "127.0.0.1:") || r.DeviceUUID != hubUUID || !strings.HasPrefix(r.VMAC, "vmac:") {
		t.Fatalf("first record: %+v", r)
	}
	h.uri = "wss://" + r.Address + "/"
	return h
}

func (h *hubRun) next(t *testing.T) *types.SCHubRecord {
	t.Helper()
	select {
	case r := <-h.records:
		return r
	case <-h.done:
		t.Fatalf("the hub ended: %v", h.err)
	case <-time.After(10 * time.Second):
		t.Fatal("no record")
	}
	return nil
}

// await returns the next record of the event, skipping others.
func (h *hubRun) await(t *testing.T, event string) *types.SCHubRecord {
	t.Helper()
	for {
		if r := h.next(t); r.Event == event {
			return r
		}
	}
}

func (h *hubRun) stop(t *testing.T) {
	t.Helper()
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the hub did not stop")
	}
}

// A node connects to the hub function, and both describe the connection. By default the
// Hello option goes both ways (AB.2.3.1.2).
func TestSCConnectAndHubRun(t *testing.T) {
	c := newCreds(t)
	h := runHub(t, c)
	cfg := config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
	var debug bytes.Buffer
	cfg.Debug = true
	res, err := SCConnect(t.Context(), &cfg, &debug)
	if err != nil {
		t.Fatal(err)
	}
	if res.Hub != h.uri || res.Status != "primary" || !strings.HasPrefix(res.VMAC, "vmac:") || res.Peer == nil ||
		res.Peer.DeviceUUID != hubUUID || res.Peer.Capabilities == nil || !res.Peer.Capabilities.Hello || res.Peer.Capabilities.IdentityRelay ||
		res.Peer.Certificate == nil || !strings.Contains(res.Peer.Certificate.Subject, "CN=hub") {
		t.Fatalf("%+v %+v", res, res.Peer)
	}
	if !strings.Contains(debug.String(), "BACnet/SC admitted") {
		t.Errorf("debug: %q", debug.String())
	}
	admitted := h.await(t, types.SCHubAdmitted)
	if admitted.Peer == nil || admitted.Peer.VMAC != res.VMAC || admitted.Peer.DeviceUUID != nodeUUID || admitted.Connection == 0 ||
		admitted.Peer.Capabilities == nil || !admitted.Peer.Capabilities.Hello || !strings.Contains(admitted.Peer.Certificate.Subject, "CN=node") {
		t.Errorf("admitted: %+v %+v", admitted, admitted.Peer)
	}
	if closed := h.await(t, types.SCHubClosed); closed.Connection != admitted.Connection {
		t.Errorf("closed: %+v", closed)
	}
	h.stop(t)
	if h.err != nil || h.summary.Admitted != 1 || h.summary.Records < 3 || h.summary.Address == "" {
		t.Errorf("summary %+v %v", h.summary, h.err)
	}
}

// lockedBuffer is a debug or log output that the command and the library's goroutines
// write at the same time, as os.Stderr allows.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// slowWriter holds each write that reports an admission, as a debug output that is slow
// to take a line does.
type slowWriter struct{ lockedBuffer }

func (w *slowWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("admitted")) {
		time.Sleep(300 * time.Millisecond)
	}
	return w.lockedBuffer.Write(p)
}

// The node delivers its facts on a goroutine of its own: with the debug output slow to take
// the admission, the connection is still known once the node is connected.
func TestSCConnectWithASlowDebugOutput(t *testing.T) {
	c := newCreds(t)
	h := runHub(t, c)
	cfg := config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
	cfg.Debug = true
	var debug slowWriter
	res, err := SCConnect(t.Context(), &cfg, &debug)
	if err != nil {
		t.Fatal(err)
	}
	if res.Hub != h.uri || res.Peer == nil || res.Peer.DeviceUUID != hubUUID {
		t.Fatalf("%+v %+v", res, res.Peer)
	}
}

// --sc-legacy-hello omits the Hello option: from the node's Connect-Request, or from the
// hub function's Connect-Accept. The other side's Hello is still recorded.
func TestSCLegacyHello(t *testing.T) {
	c := newCreds(t)
	for _, tc := range []struct {
		name                  string
		nodeLegacy, hubLegacy bool
	}{
		{"legacy node, default hub", true, false},
		{"default node, legacy hub", false, true},
		{"legacy node, legacy hub", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := runHub(t, c, func(cfg *config.SCHubRunConfig) { cfg.SCLegacyHello = tc.hubLegacy })
			cfg := config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
			cfg.SCLegacyHello = tc.nodeLegacy
			res, err := SCConnect(t.Context(), &cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.Peer.Capabilities == nil || res.Peer.Capabilities.Hello != !tc.hubLegacy {
				t.Errorf("the node recorded %+v of the hub", res.Peer.Capabilities)
			}
			admitted := h.await(t, types.SCHubAdmitted)
			if admitted.Peer.Capabilities == nil || admitted.Peer.Capabilities.Hello != !tc.nodeLegacy {
				t.Errorf("the hub recorded %+v of the node", admitted.Peer.Capabilities)
			}
		})
	}
}

// The default verification (AB.7.4) accepts a peer whose issuer certificate has expired;
// --sc-strict-x509 refuses it, in both roles.
func TestSCStrictX509(t *testing.T) {
	c := newCreds(t)
	old, err := sctest.NewValidity(t.TempDir(), "old", time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	staleHub, err := old.Valid("hub")
	if err != nil {
		t.Fatal(err)
	}
	staleNode, err := old.Valid("node")
	if err != nil {
		t.Fatal(err)
	}
	// Both CA certificates, the expired one among them.
	var cas []byte
	for _, ca := range []string{c.pki.CA, old.CA} {
		b, err := os.ReadFile(ca)
		if err != nil {
			t.Fatal(err)
		}
		cas = append(cas, b...)
	}
	bundle := filepath.Join(t.TempDir(), "cas.pem")
	if err := os.WriteFile(bundle, cas, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, strict := range []bool{false, true} {
		// The node verifies a hub whose issuer certificate expired.
		h := runHub(t, c, func(cfg *config.SCHubRunConfig) { cfg.TLSCert, cfg.TLSKey = staleHub.Cert, staleHub.Key })
		cfg := config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
		cfg.TLSCA, cfg.SCStrictX509 = bundle, strict
		_, err := SCConnect(t.Context(), &cfg, nil)
		if (strict && errCode(err) != errs.CodeSCPeerCertificate) || (!strict && err != nil) {
			t.Errorf("node, strict %v: %v", strict, err)
		}
		// The hub function verifies a node whose issuer certificate expired.
		h = runHub(t, c, func(cfg *config.SCHubRunConfig) { cfg.TLSCA, cfg.SCStrictX509 = bundle, strict })
		cfg = config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
		cfg.TLSCert, cfg.TLSKey = staleNode.Cert, staleNode.Key
		_, err = SCConnect(t.Context(), &cfg, nil)
		if (strict && errCode(err) != errs.CodeSCRefused) || (!strict && err != nil) {
			t.Errorf("hub, strict %v: %v", strict, err)
		}
	}
}

// Why a node is not connected: the error codes of the transport.
func TestSCConnectFailures(t *testing.T) {
	c := newCreds(t)
	h := runHub(t, c)

	// The hub's certificate is not signed by bacnetctl's CA.
	cfg := config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
	cfg.TLSCA = c.otherCA
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeSCPeerCertificate {
		t.Errorf("untrusted hub: %v", err)
	}
	// bacnetctl's certificate is not signed by the hub's CA.
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
	cfg.TLSCert, cfg.TLSKey = c.other.Cert, c.other.Key
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeSCRefused {
		t.Errorf("refused by the hub: %v", err)
	}
	// Nothing listens.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedURI := "wss://" + ln.Addr().String() + "/"
	_ = ln.Close()
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(closedURI)}
	cfg.SCConnectWait = 300
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeSCConnectFailed {
		t.Errorf("no hub: %v", err)
	}
	// A hub that accepts the TCP connection and says nothing: the connect wait runs out.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt("wss://" + silent.Addr().String() + "/")}
	cfg.SCConnectWait = 300
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeSCConnectFailed || !strings.Contains(err.Error(), "connect wait 300ms") {
		t.Errorf("silent hub: %v", err)
	}
	// The primary cannot be reached: the failover hub function admits the node.
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(closedURI)}
	cfg.SCFailoverHub = h.uri
	if res, err := SCConnect(t.Context(), &cfg, nil); err != nil || res.Status != "failover" || res.Hub != h.uri {
		t.Errorf("failover: %+v %v", res, err)
	}
	// Neither can be reached: the command does not wait for the connect wait.
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(closedURI)}
	cfg.SCFailoverHub = closedURI + "x"
	start := time.Now()
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeSCConnectFailed || time.Since(start) > 4*time.Second {
		t.Errorf("no hub at all: %v after %v", err, time.Since(start))
	}
	// A configuration that cannot be loaded is invalid input, before any connection.
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(h.uri)}
	cfg.TLSKey = c.hub.Key
	if _, err := SCConnect(t.Context(), &cfg, nil); errCode(err) != errs.CodeInvalidConfig {
		t.Errorf("wrong key: %v", err)
	}
	// The command's context ends while it waits.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cfg = config.SCConnectConfig{SCConfig: c.nodeAt(closedURI)}
	if _, err := SCConnect(ctx, &cfg, nil); err == nil {
		t.Error("connected with an ended context")
	}
}

// --max-connections-per-certificate refuses one more node with a certificate that is in
// use, and no other; without it the certificate is admitted again.
func TestHubRunPerCertificate(t *testing.T) {
	c := newCreds(t)
	open := func(t *testing.T, cfg config.SCConfig) error {
		t.Helper()
		node, _, err := OpenNode(t.Context(), &cfg, nil)
		if err == nil {
			t.Cleanup(func() { _ = node.Close() })
		}
		return err
	}
	for _, limit := range []uint32{0, 1} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			h := runHub(t, c, func(cfg *config.SCHubRunConfig) { cfg.MaxPerCertificate = limit })
			first := c.nodeAt(h.uri)
			if err := open(t, first); err != nil {
				t.Fatal(err)
			}
			h.await(t, types.SCHubAdmitted)
			// Another device with the same certificate.
			second := first
			second.SCUUID = srvUUID
			err := open(t, second)
			if limit == 0 {
				if err != nil {
					t.Fatalf("no limit: %v", err)
				}
				return
			}
			if errCode(err) != errs.CodeSCConnectFailed {
				t.Errorf("over the limit: %v", err)
			}
			if r := h.await(t, sc.FactLimit.String()); r.Error != sc.ErrTooManyPerCertificate.Error() {
				t.Errorf("limit record: %+v", r)
			}
			// Another certificate has places of its own.
			other := c.nodeAt(h.uri)
			other.TLSCert, other.TLSKey, other.SCUUID = c.srv.Cert, c.srv.Key, srvUUID
			if err := open(t, other); err != nil {
				t.Errorf("another certificate: %v", err)
			}
		})
	}
}

// The largest limit leaves a place to others when twice the limit is open.
func TestCheckSCHubPerCertificate(t *testing.T) {
	c := newCreds(t)
	cfg := config.SCHubRunConfig{SCCredentials: c.credentials(c.hub, hubUUID)}
	if MaxSCPerCertificate != 511 || 2*MaxSCPerCertificate >= sc.DefaultMaxConnections {
		t.Errorf("MaxSCPerCertificate %d of %d places: the help and the documents say 511 of 1024", MaxSCPerCertificate, sc.DefaultMaxConnections)
	}
	for n, ok := range map[uint32]bool{0: true, 1: true, MaxSCPerCertificate: true, MaxSCPerCertificate + 1: false, 1<<32 - 1: false} {
		cfg.MaxPerCertificate = n
		if err := CheckSCHub(&cfg); (err == nil) != ok {
			t.Errorf("limit %d: %v", n, err)
		}
	}
}

func TestHubRunErrors(t *testing.T) {
	c := newCreds(t)
	good := config.SCHubRunConfig{SCCredentials: c.credentials(c.hub, hubUUID)}
	if err := CheckSCHub(&good); err != nil {
		t.Fatal(err)
	}
	for _, listen := range []string{"127.0.0.1", "nonsense", "127.0.0.1:"} {
		cfg := good
		cfg.Listen = listen
		if _, err := HubRun(t.Context(), &cfg, nil, nil); errCode(err) != errs.CodeInvalidInput {
			t.Errorf("--listen %q: %v", listen, err)
		}
	}
	cfg := good
	cfg.TLSCA = filepath.Join(t.TempDir(), "missing")
	if _, err := HubRun(t.Context(), &cfg, nil, nil); errCode(err) != errs.CodeInputFileOpenFailed {
		t.Errorf("missing CA: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	cfg = good
	cfg.Listen = ln.Addr().String()
	if _, err := HubRun(t.Context(), &cfg, nil, nil); errCode(err) != errs.CodeTransportPortInUse {
		t.Errorf("address in use: %v", err)
	}
	if err := listenError("x", errors.New("boom")); errCode(err) != errs.CodeTransportBindFailed {
		t.Errorf("listen error: %v", err)
	}
	// stdout fails: the listening record cannot be written.
	cfg = good
	failed := errors.New("closed pipe")
	if _, err := HubRun(t.Context(), &cfg, nil, func(*types.SCHubRecord) error { return failed }); errCode(err) != errs.CodeOutputWriteFailed {
		t.Errorf("output: %v", err)
	}
	// --duration ends it.
	cfg = good
	cfg.Duration = 1
	start := time.Now()
	summary, err := HubRun(t.Context(), &cfg, io.Discard, func(*types.SCHubRecord) error { return nil })
	if err != nil || summary.Records != 1 || time.Since(start) < time.Second {
		t.Errorf("duration: %+v %v", summary, err)
	}
}

// A duplicate VMAC is retried with a new one: it is not the end of the attempts.
func TestSCWatch(t *testing.T) {
	w := newSCWatch(&config.SCConfig{SCHub: "wss://a/", SCFailoverHub: "wss://b/"}, nil)
	failed := func() bool {
		select {
		case <-w.failed:
			return true
		default:
			return false
		}
	}
	w.observe(sc.Fact{Kind: sc.FactRefused, Conn: sc.ConnInfo{URI: "wss://a/"}, Err: &sc.NAKError{Code: sc.ErrorCodeNodeDuplicateVMAC}})
	w.observe(sc.Fact{Kind: sc.FactRefused, Conn: sc.ConnInfo{URI: "wss://b/"}, Err: sc.ErrConnectWait})
	if failed() {
		t.Fatal("failed after a duplicate VMAC")
	}
	w.observe(sc.Fact{Kind: sc.FactRefused, Conn: sc.ConnInfo{URI: "wss://a/"}, Err: sc.ErrConnectWait})
	if !failed() {
		t.Fatal("not failed after both refused")
	}
	// Once more changes nothing.
	w.observe(sc.Fact{Kind: sc.FactRefused, Conn: sc.ConnInfo{URI: "wss://a/"}, Err: sc.ErrConnectWait})
	if refused := w.lastRefusal(); !errors.Is(refused, sc.ErrConnectWait) {
		t.Errorf("refused: %v", refused)
	}
}

func TestHubQueue(t *testing.T) {
	q := &hubQueue{ch: make(chan *types.SCHubRecord, 1)}
	q.push(&types.SCHubRecord{})
	q.push(&types.SCHubRecord{})
	<-q.ch
	third := &types.SCHubRecord{}
	q.push(third)
	if q.dropped != 1 || !third.Gap {
		t.Errorf("dropped %d, gap %v", q.dropped, third.Gap)
	}
	r := hubRecord(sc.Fact{Kind: sc.FactRefused, Conn: sc.ConnInfo{ID: 3}, Err: sc.ErrRefused})
	if r.Event != types.SCHubRefused || r.Connection != 3 || r.Error != sc.ErrRefused.Error() || r.Peer.Capabilities != nil {
		t.Errorf("refused: %+v", r)
	}
}

// The client commands and the server over BACnet/SC: a simulated device served as a
// node of the hub function, read and discovered by another node.
func TestSCClientAndServer(t *testing.T) {
	c := newCreds(t)
	h := runHub(t, c)

	srv := config.ServerRunConfig{MaxAPDU: DefaultServerMaxAPDU, Debug: true}
	srv.SCConfig = config.SCConfig{SCHub: h.uri, SCCredentials: c.credentials(c.srv, srvUUID)}
	ctx, cancel := context.WithCancel(context.Background())
	records := make(chan *types.ServerRecord, 16)
	done := make(chan struct{})
	var summary types.ServerSummary
	var serveErr error
	logs := &lockedWriter{w: &bytes.Buffer{}}
	go func() {
		defer close(done)
		summary, serveErr = Serve(ctx, &srv, "", logs, func(r *types.ServerRecord) error {
			records <- r
			return nil
		})
	}()
	defer func() {
		cancel()
		<-done
	}()
	var listening *types.ServerRecord
	select {
	case listening = <-records:
	case <-done:
		t.Fatalf("the server ended: %v", serveErr)
	case <-time.After(10 * time.Second):
		t.Fatal("no listening record")
	}
	if listening.Event != types.ServerListening || !strings.HasPrefix(listening.Address, "vmac:") || listening.Hub != h.uri {
		t.Fatalf("listening: %+v", listening)
	}
	vmac := listening.Address

	sock := config.SocketConfig{Timeout: 2000, Retries: 1, SCConfig: c.nodeAt(h.uri)}
	dev, err := DeviceInfo(t.Context(), &config.DeviceConfig{ConnConfig: config.ConnConfig{SocketConfig: sock, Device: vmac}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Target != vmac || dev.Name == "" {
		t.Errorf("device: %+v", dev)
	}
	found, err := Discover(t.Context(), &config.DiscoverConfig{SocketConfig: sock, Wait: 1000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if found.Count != 1 || found.Devices[0].Address != vmac {
		t.Errorf("discover: %+v", found)
	}
	uni, err := Discover(t.Context(), &config.DiscoverConfig{SocketConfig: sock, Wait: 1000, Target: vmac}, nil)
	if err != nil || uni.Target != vmac || uni.Count != 1 {
		t.Errorf("discover --target: %+v %v", uni, err)
	}
	// The allow-list names a refused destination by its VMAC.
	denied := sock
	denied.AllowNoConfirmed = true
	_, err = DeviceInfo(t.Context(), &config.DeviceConfig{ConnConfig: config.ConnConfig{SocketConfig: denied, Device: vmac}}, nil)
	if e, ok := errs.As(err); !ok || e.Policy == nil || e.Policy.Target.Address != vmac {
		t.Errorf("allow-list: %+v", err)
	}
	// A wrong address over BACnet/SC.
	if _, err := DeviceInfo(t.Context(), &config.DeviceConfig{ConnConfig: config.ConnConfig{SocketConfig: sock, Device: "10.0.0.1"}}, nil); errCode(err) != errs.CodeInvalidAddress {
		t.Errorf("IP device over BACnet/SC: %v", err)
	}
	// Open over BACnet/SC: the session knows its hub, and --debug says so. The node's
	// debug lines come from its own goroutine.
	var debug lockedBuffer
	dsock := sock
	dsock.Debug = true
	s, err := Open(t.Context(), &dsock, &debug)
	if err != nil {
		t.Fatal(err)
	}
	if !s.SC() || s.Hub.PeerUUID.String() != hubUUID || !strings.Contains(debug.String(), "connected to the hub at "+h.uri) {
		t.Errorf("session: %+v %q", s.Hub, debug.String())
	}
	if !strings.HasPrefix(s.Addr(s.LocalEndpoint()), "vmac:") {
		t.Errorf("local: %s", s.Addr(s.LocalEndpoint()))
	}
	_ = s.Close()
	// A node that cannot connect: Open reports it.
	bad := sock
	bad.TLSCA = c.otherCA
	if _, err := Open(t.Context(), &bad, nil); errCode(err) != errs.CodeSCPeerCertificate {
		t.Errorf("Open with an untrusted hub: %v", err)
	}

	cancel()
	<-done
	if serveErr != nil || summary.Address != vmac {
		t.Errorf("server: %+v %v", summary, serveErr)
	}
	if !strings.Contains(logs.String(), "BACnet/SC through the hub at "+h.uri) {
		t.Errorf("start line: %q", logs.String())
	}
}

// Events over BACnet/SC name the node in the summary.
func TestSCEvents(t *testing.T) {
	c := newCreds(t)
	h := runHub(t, c)
	cfg := config.EventsConfig{SocketConfig: config.SocketConfig{SCConfig: c.nodeAt(h.uri)}, Duration: 1}
	var logs bytes.Buffer
	summary, err := Events(t.Context(), &cfg, &logs, func(*types.EventRecord) error { return nil })
	if err != nil || !strings.HasPrefix(summary.Target, "BACnet/SC node vmac:") {
		t.Errorf("%+v %v", summary, err)
	}
	// A server over BACnet/SC that cannot connect is not served.
	srv := config.ServerRunConfig{MaxAPDU: DefaultServerMaxAPDU, SCConfig: c.nodeAt(h.uri)}
	srv.TLSCA = c.otherCA
	if _, err := Serve(t.Context(), &srv, "", nil, nil); errCode(err) != errs.CodeSCPeerCertificate {
		t.Errorf("server: %v", err)
	}
}

// lockedWriter is a writer that goroutines share.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (l *lockedWriter) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return fmt.Sprint(l.w)
}
