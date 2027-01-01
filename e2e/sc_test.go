// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/bacnetctl/internal/sctest"
)

// background runs the bacnetctl binary until the test ends, and returns its stdout as
// JSON records.
func background(t *testing.T, args ...string) (<-chan map[string]any, *bytes.Buffer) {
	t.Helper()
	bin := os.Getenv("BACNETCTL_E2E_BIN")
	if bin == "" {
		t.Fatal("BACNETCTL_E2E_BIN is not set; run make e2e")
	}
	cmd := exec.Command(bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan map[string]any, 64)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				lines <- m
			}
		}
		close(lines)
	}()
	return lines, &stderr
}

func nextRecord(t *testing.T, lines <-chan map[string]any, stderr *bytes.Buffer) map[string]any {
	t.Helper()
	select {
	case m, ok := <-lines:
		if !ok {
			t.Fatalf("stdout ended\n%s", stderr.String())
		}
		return m
	case <-time.After(30 * time.Second):
		t.Fatalf("no record\n%s", stderr.String())
	}
	return nil
}

// The built binary over BACnet/SC on loopback: a hub function (sc hub run), the simulated
// device as a node of it (server run --sc-hub), and the client commands as another node.
func TestBACnetSC(t *testing.T) {
	dir := t.TempDir()
	pki, err := sctest.New(dir, "e2e")
	if err != nil {
		t.Fatal(err)
	}
	creds := func(name, uuid string) []string {
		f, err := pki.Valid(name)
		if err != nil {
			t.Fatal(err)
		}
		return []string{"--tls-cert", f.Cert, "--tls-key", f.Key, "--tls-ca", pki.CA, "--sc-uuid", uuid}
	}

	hubLines, hubErr := background(t, append([]string{"sc", "hub", "run", "--format", "json"},
		creds("hub", "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f")...)...)
	listening := nextRecord(t, hubLines, hubErr)
	addr, _ := listening["address"].(string)
	if listening["event"] != "listening" || !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("hub listening record: %v", listening)
	}
	hub := "wss://" + addr + "/"

	srvLines, srvErr := background(t, append([]string{"server", "run", "--format", "json", "--sc-hub", hub},
		creds("server", "3c2b1a09-8765-4321-8fed-cba987654321")...)...)
	served := nextRecord(t, srvLines, srvErr)
	vmac, _ := served["address"].(string)
	if served["event"] != "listening" || !strings.HasPrefix(vmac, "vmac:") || served["hub"] != hub {
		t.Fatalf("server listening record: %v", served)
	}

	node := append([]string{"--sc-hub", hub}, creds("node", "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa")...)
	if out := want(t, 0, append([]string{"read", "--device", vmac, "av:1", "pv"}, node...)...); strings.TrimSpace(out) != "21" {
		t.Errorf("read: %q", out)
	}
	var read struct{ Target string }
	decodeJSON(t, want(t, 0, append([]string{"read", "--device", vmac, "av:1", "pv", "--format", "json"}, node...)...), &read)
	if read.Target != vmac {
		t.Errorf("read target %q, want %q", read.Target, vmac)
	}
	want(t, 0, append([]string{"write", "--device", vmac, "bv:1", "pv", "active"}, node...)...)
	if rec := nextRecord(t, srvLines, srvErr); rec["event"] != "write" || rec["object"] != "binary-value:1" {
		t.Errorf("write record: %v", rec)
	}
	var found struct {
		Count   int
		Devices []struct{ Address string }
	}
	decodeJSON(t, want(t, 0, append([]string{"discover", "--wait", "1000", "--format", "json"}, node...)...), &found)
	if found.Count != 1 || found.Devices[0].Address != vmac {
		t.Errorf("discover: %+v", found)
	}
	var conn struct {
		Hub  string
		Peer struct {
			DeviceUUID   string `json:"device_uuid"`
			Capabilities struct{ Hello bool }
		}
	}
	decodeJSON(t, want(t, 0, append([]string{"sc", "connect", "--format", "json"}, node...)...), &conn)
	// By default the hub function's Connect-Accept carries the Hello option.
	if conn.Hub != hub || conn.Peer.DeviceUUID != "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f" || !conn.Peer.Capabilities.Hello {
		t.Errorf("sc connect: %+v", conn)
	}

	// The hub function reported every node it admitted.
	admitted := 0
	deadline := time.After(10 * time.Second)
	for admitted < 6 {
		select {
		case m, ok := <-hubLines:
			if !ok {
				t.Fatalf("hub stdout ended\n%s", hubErr.String())
			}
			if m["event"] == "admitted" {
				admitted++
			}
		case <-deadline:
			t.Fatalf("%d admitted records, want 6 (server, read twice, write, discover, connect)", admitted)
		}
	}
}

// hubOf starts `sc hub run` with args and returns its URI and its records.
func hubOf(t *testing.T, args ...string) (string, <-chan map[string]any, *bytes.Buffer) {
	t.Helper()
	lines, stderr := background(t, append([]string{"sc", "hub", "run", "--format", "json"}, args...)...)
	listening := nextRecord(t, lines, stderr)
	addr, _ := listening["address"].(string)
	if listening["event"] != "listening" || !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("hub listening record: %v", listening)
	}
	return "wss://" + addr + "/", lines, stderr
}

// admittedHello waits for the hub's next admitted record and returns whether the node
// sent the Hello option.
func admittedHello(t *testing.T, lines <-chan map[string]any, stderr *bytes.Buffer) bool {
	t.Helper()
	for {
		m := nextRecord(t, lines, stderr)
		if m["event"] != "admitted" {
			continue
		}
		peer, _ := m["peer"].(map[string]any)
		caps, _ := peer["capabilities"].(map[string]any)
		hello, ok := caps["hello"].(bool)
		if !ok {
			t.Fatalf("admitted record without capabilities: %v", m)
		}
		return hello
	}
}

// The Hello option both ways by default, --sc-legacy-hello on either side, and the
// refusals of the certificate verification and of an unusable --tls-ca.
func TestBACnetSCHelloAndCertificates(t *testing.T) {
	dir := t.TempDir()
	pki, err := sctest.New(dir, "e2e")
	if err != nil {
		t.Fatal(err)
	}
	other, err := sctest.New(dir, "other")
	if err != nil {
		t.Fatal(err)
	}
	creds := func(p *sctest.PKI, name, uuid string) []string {
		f, err := p.Valid(name)
		if err != nil {
			t.Fatal(err)
		}
		return []string{"--tls-cert", f.Cert, "--tls-key", f.Key, "--tls-ca", p.CA, "--sc-uuid", uuid}
	}
	const hubID, nodeID = "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f", "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa"
	type peer struct {
		Capabilities struct{ Hello bool }
	}
	connect := func(hub string, extra ...string) peer {
		t.Helper()
		var res struct{ Peer peer }
		args := append([]string{"sc", "connect", "--format", "json", "--sc-hub", hub}, creds(pki, "node", nodeID)...)
		decodeJSON(t, want(t, 0, append(args, extra...)...), &res)
		return res.Peer
	}

	hub, lines, stderr := hubOf(t, creds(pki, "hub", hubID)...)
	if p := connect(hub); !p.Capabilities.Hello || !admittedHello(t, lines, stderr) {
		t.Error("default node and hub: no Hello both ways")
	}
	if p := connect(hub, "--sc-legacy-hello"); !p.Capabilities.Hello || admittedHello(t, lines, stderr) {
		t.Error("legacy node: the node sent Hello, or the hub sent none")
	}
	legacyHub, legacyLines, legacyErr := hubOf(t, append(creds(pki, "legacy-hub", hubID), "--sc-legacy-hello")...)
	if p := connect(legacyHub); p.Capabilities.Hello || !admittedHello(t, legacyLines, legacyErr) {
		t.Error("legacy hub: the hub sent Hello, or the node sent none")
	}

	// A node certificate of another CA: the hub refuses it (sc_refused).
	args := append([]string{"sc", "connect", "--format", "json", "--sc-hub", hub}, creds(other, "stranger", nodeID)...)
	args = append(args, "--tls-ca", pki.CA)
	if out := want(t, 4, args...); !strings.Contains(out, `"code": "sc_refused"`) {
		t.Errorf("unknown node certificate: %s", out)
	}
	// A hub certificate that no certificate of --tls-ca signed (sc_peer_certificate).
	args = append([]string{"sc", "connect", "--format", "json", "--sc-hub", hub}, creds(pki, "node", nodeID)...)
	args = append(args, "--tls-ca", other.CA)
	if out := want(t, 4, args...); !strings.Contains(out, `"code": "sc_peer_certificate"`) {
		t.Errorf("unknown hub certificate: %s", out)
	}
	// An empty --tls-ca bundle is invalid_config, exit 3, before any connection.
	empty := filepath.Join(dir, "empty.pem")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	args = append([]string{"sc", "connect", "--format", "json", "--sc-hub", hub}, creds(pki, "node", nodeID)...)
	args = append(args, "--tls-ca", empty)
	if out := want(t, 3, args...); !strings.Contains(out, `"code": "invalid_config"`) || !strings.Contains(out, "no PEM certificate") {
		t.Errorf("empty --tls-ca: %s", out)
	}
}

// sc hub run --max-connections-per-certificate: a served device holds its certificate's
// one place, a second node with that certificate is refused, and one with another
// certificate is not. Without the flag both are admitted.
func TestBACnetSCPerCertificate(t *testing.T) {
	dir := t.TempDir()
	pki, err := sctest.New(dir, "e2e")
	if err != nil {
		t.Fatal(err)
	}
	creds := func(name, uuid string) []string {
		f, err := pki.Valid(name)
		if err != nil {
			t.Fatal(err)
		}
		return []string{"--tls-cert", f.Cert, "--tls-key", f.Key, "--tls-ca", pki.CA, "--sc-uuid", uuid}
	}
	const serverID, nodeID = "3c2b1a09-8765-4321-8fed-cba987654321", "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa"
	hubCreds := creds("hub", "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f")
	server, other := creds("server", serverID), creds("node", nodeID)
	// A second device with the server's certificate.
	shared := append(append([]string{}, server[:len(server)-1]...), nodeID)

	serve := func(extra ...string) (string, <-chan map[string]any, *bytes.Buffer) {
		t.Helper()
		hub, lines, stderr := hubOf(t, append(append([]string{}, hubCreds...), extra...)...)
		srv, srvErr := background(t, append([]string{"server", "run", "--format", "json", "--sc-hub", hub}, server...)...)
		if m := nextRecord(t, srv, srvErr); m["event"] != "listening" {
			t.Fatalf("server: %v", m)
		}
		return hub, lines, stderr
	}
	connect := func(code int, hub string, creds []string) string {
		t.Helper()
		return want(t, code, append([]string{"sc", "connect", "--format", "json", "--sc-hub", hub}, creds...)...)
	}

	hub, lines, stderr := serve("--max-connections-per-certificate", "1")
	if out := connect(4, hub, shared); !strings.Contains(out, `"code": "sc_connect_failed"`) {
		t.Errorf("over the limit: %s", out)
	}
	for {
		m := nextRecord(t, lines, stderr)
		if m["event"] != "limit" {
			continue
		}
		if m["error"] != "sc: too many connections with this certificate" {
			t.Errorf("limit record: %v", m)
		}
		break
	}
	connect(0, hub, other)

	hub, _, _ = serve()
	connect(0, hub, shared)
}
