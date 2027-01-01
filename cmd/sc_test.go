// SPDX-License-Identifier: MIT

package cmd

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/bacnetctl/internal/sctest"
	"github.com/otfabric/bacnetctl/internal/types"
)

const (
	testHubUUID  = "0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f"
	testNodeUUID = "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa"
)

// scPKI is a CA with the credentials of a hub function and a node, and a CA nobody trusts.
type scPKI struct {
	ca, otherCA string
	hub, node   sctest.Files
}

func newSCPKI(t *testing.T) scPKI {
	t.Helper()
	dir := t.TempDir()
	p, err := sctest.New(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	o, err := sctest.New(dir, "other")
	if err != nil {
		t.Fatal(err)
	}
	k := scPKI{ca: p.CA, otherCA: o.CA}
	if k.hub, err = p.Valid("hub"); err != nil {
		t.Fatal(err)
	}
	if k.node, err = p.Valid("node"); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k scPKI) hubArgs() []string {
	return []string{"--tls-cert", k.hub.Cert, "--tls-key", k.hub.Key, "--tls-ca", k.ca, "--sc-uuid", testHubUUID}
}

func (k scPKI) nodeArgs(hub string) []string {
	return []string{"--sc-hub", hub, "--tls-cert", k.node.Cert, "--tls-key", k.node.Key, "--tls-ca", k.ca, "--sc-uuid", testNodeUUID}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func awaitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			_ = c.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing listens on %s", addr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSCUUID(t *testing.T) {
	out := strings.TrimSpace(run(t, "sc", "uuid").want(t, 0).stdout)
	if len(out) != 36 || out[14] != '4' {
		t.Errorf("uuid: %q", out)
	}
	var r types.SCUUIDResult
	run(t, "sc", "uuid", "--format", "json").want(t, 0).decode(t, &r)
	if len(r.UUID) != 36 || r.UUID == out {
		t.Errorf("uuid as JSON: %+v", r)
	}
	run(t, "sc", "uuid", "--format", "table").want(t, 0).has(t, "UUID")
	run(t, "sc").want(t, 0).has(t, "uuid", "connect", "hub")
	run(t, "sc", "hub").want(t, 0).has(t, "run")
}

// sc hub run and sc connect: the node and the hub function describe one connection.
func TestSCHubRunAndConnect(t *testing.T) {
	k := newSCPKI(t)
	addr := freeAddr(t)
	wait := start(t, append([]string{"sc", "hub", "run", "--listen", addr, "--duration", "2", "--format", "json"}, k.hubArgs()...)...)
	awaitListening(t, addr)
	hub := "wss://" + addr + "/"

	var res types.SCConnectResult
	run(t, append([]string{"sc", "connect", "--format", "json"}, k.nodeArgs(hub)...)...).want(t, 0).decode(t, &res)
	if res.Hub != hub || res.Status != "primary" || res.Peer == nil || res.Peer.DeviceUUID != testHubUUID ||
		res.Peer.Capabilities == nil || !res.Peer.Capabilities.Hello || res.Peer.Capabilities.IdentityRelay {
		t.Errorf("connect: %+v %+v", res, res.Peer)
	}
	run(t, append([]string{"sc", "connect"}, k.nodeArgs(hub)...)...).want(t, 0).has(t, "Hub capabilities:", "Hello", "CN=hub")
	// The flags of the node's Hello option and of the verification.
	run(t, append([]string{"sc", "connect", "--sc-legacy-hello", "--sc-strict-x509"}, k.nodeArgs(hub)...)...).want(t, 0).has(t, "Hub capabilities:")
	run(t, append([]string{"sc", "connect", "--format", "table"}, k.nodeArgs(hub)...)...).want(t, 0).has(t, "PROPERTY", "Node VMAC")

	// The hub refuses nothing; a node that refuses the hub's certificate fails.
	untrusted := k.nodeArgs(hub)
	untrusted[len(untrusted)-3] = k.otherCA
	if e := run(t, append([]string{"sc", "connect", "--format", "json"}, untrusted...)...).want(t, 4).failure(t); e.Code != "sc_peer_certificate" {
		t.Errorf("untrusted hub: %+v", e)
	}
	// A device addressed by IP over BACnet/SC.
	if e := run(t, append([]string{"read", "--device", "10.0.0.1", "--format", "json", "av:1", "pv"}, k.nodeArgs(hub)...)...).want(t, 3).failure(t); e.Code != "invalid_input" {
		t.Errorf("IP over BACnet/SC: %+v", e)
	}

	r := wait().want(t, 0)
	sc := bufio.NewScanner(strings.NewReader(r.stdout))
	events := map[string]int{}
	for sc.Scan() {
		var rec types.SCHubRecord
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			t.Fatalf("record %q: %v", sc.Text(), err)
		}
		events[rec.Event]++
	}
	if events["listening"] != 1 || events["admitted"] != 4 || events["closed"] != 4 {
		t.Errorf("records: %v\n%s", events, r.stdout)
	}
	r.errHas(t, "hub function on "+addr, "4 connections admitted")
	key, _ := os.ReadFile(k.hub.Key)
	r.lacks(t, strings.TrimSpace(string(key)))
}

// sc hub run takes the limit per certificate from its flag and from the environment, and
// says so; without either it has none.
func TestSCHubPerCertificateFlag(t *testing.T) {
	k := newSCPKI(t)
	args := append([]string{"sc", "hub", "run", "--duration", "1", "--format", "json"}, k.hubArgs()...)
	const says = "At most 3 connected with the same certificate"
	if r := run(t, args...).want(t, 0); strings.Contains(r.stderr, "same certificate") {
		t.Errorf("a limit by default: %s", r.stderr)
	}
	run(t, append(args, "--max-connections-per-certificate", "3")...).want(t, 0).errHas(t, says)
	t.Setenv("BACNETCTL_SC_MAX_CONNECTIONS_PER_CERTIFICATE", "3")
	run(t, args...).want(t, 0).errHas(t, says)
	// The flag wins, and 0 turns it off.
	if r := run(t, append(args, "--max-connections-per-certificate", "0")...).want(t, 0); strings.Contains(r.stderr, "same certificate") {
		t.Errorf("the flag does not win: %s", r.stderr)
	}
}

func TestSCErrors(t *testing.T) {
	k := newSCPKI(t)
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"connect without a hub":     {[]string{"sc", "connect"}, 3, "invalid_input"},
		"connect without a uuid":    {[]string{"sc", "connect", "--sc-hub", "wss://h/", "--tls-cert", "a", "--tls-key", "b", "--tls-ca", "c"}, 3, "invalid_input"},
		"connect with ws":           {append([]string{"sc", "connect"}, k.nodeArgs("ws://127.0.0.1:1/")...), 3, "invalid_input"},
		"failover alone":            {[]string{"read", "--sc-failover-hub", "wss://h/", "--device", "10.0.0.1", "av:1", "pv"}, 3, "invalid_input"},
		"hub without credentials":   {[]string{"sc", "hub", "run"}, 3, "invalid_input"},
		"hub with a bad listen":     {append([]string{"sc", "hub", "run", "--listen", "nowhere"}, k.hubArgs()...), 3, "invalid_input"},
		"hub with a limit too high": {append([]string{"sc", "hub", "run", "--max-connections-per-certificate", "512"}, k.hubArgs()...), 3, "invalid_input"},
		"bbmd over SC":              {append([]string{"bbmd", "bdt", "--device", "10.0.0.1"}, k.nodeArgs("wss://127.0.0.1:1/")...), 3, "invalid_input"},
		"server over SC, port":      {append([]string{"server", "run", "--port", "0"}, k.nodeArgs("wss://127.0.0.1:1/")...), 3, "invalid_input"},
		"no hub there":              {append([]string{"sc", "connect", "--sc-connect-wait", "500"}, k.nodeArgs("wss://"+freeAddr(t)+"/")...), 4, "sc_connect_failed"},
	} {
		r := run(t, append(tc.args, "--format", "json")...).want(t, tc.code)
		if e := r.failure(t); e.Code != tc.want {
			t.Errorf("%s: %+v", name, e)
		}
	}
	// The hub function's address is taken.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	r := run(t, append([]string{"sc", "hub", "run", "--format", "json", "--listen", ln.Addr().String()}, k.hubArgs()...)...).want(t, 4)
	if e := r.failure(t); e.Code != "transport_port_in_use" {
		t.Errorf("address in use: %+v", e)
	}
}
