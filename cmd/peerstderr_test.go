// SPDX-License-Identifier: MIT

package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/otfabric/bacnetctl/internal/bac"
	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/go-bacnet/sc"
	"github.com/otfabric/go-bacnet/scws"
)

// escapedDeviceString is deviceString as text and table output show it.
const escapedDeviceString = `AHU\x1b[2J\x1b]0;title\a\r\nNEXT\u009b\u202eNAME`

// The BVLC functions the scripted hub uses (Annex AB.2).
const (
	bvlcResult          = 0x00
	bvlcEncapsulated    = 0x01
	bvlcConnectRequest  = 0x06
	bvlcConnectAccept   = 0x07
	scriptedMaxBVLC     = 1600
	scriptedErrorClass  = 7  // communication
	scriptedErrorNumber = 80 // parameter-out-of-range
)

// nakWithDetails is a BVLC-Result NAK of m whose Error Details are deviceString.
func nakWithDetails(m []byte) []byte {
	nak := []byte{bvlcResult, 0, m[2], m[3], m[0], 1, 0, 0, scriptedErrorClass, 0, scriptedErrorNumber}
	return append(nak, deviceString...)
}

// scriptedHub is a hub function on loopback that refuses with nakWithDetails: every
// Connect-Request, or with admit every message that follows one. It returns its URI.
func scriptedHub(t *testing.T, k scPKI, admit bool) string {
	t.Helper()
	base, verify, err := bac.LoadSCTLS(&config.SCCredentials{TLSCert: k.hub.Cert, TLSKey: k.hub.Key, TLSCA: k.ca})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := sc.TLSConfigWith(base, verify)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := scws.Listener{Address: "127.0.0.1:0"}.Listen(sc.ListenRequest{TLS: cfg, Subprotocol: sc.SubprotocolHub, MaxMessage: scriptedMaxBVLC})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		_ = acc.Close()
		<-done
	})
	go func() {
		defer close(done)
		for {
			c, err := acc.Accept(ctx)
			if err != nil {
				return
			}
			for {
				m, err := c.ReadMessage(ctx)
				if err != nil || len(m) < 4 {
					break
				}
				answer := nakWithDetails(m)
				switch {
				case m[0] == bvlcConnectRequest && admit:
					answer = slices.Concat([]byte{bvlcConnectAccept, 0, m[2], m[3]}, []byte{2, 0, 0, 0, 0, 9}, make([]byte, 15), []byte{1},
						[]byte{scriptedMaxBVLC >> 8, scriptedMaxBVLC & 0xFF, 1497 >> 8, 1497 & 0xFF})
				case m[0] != bvlcConnectRequest && m[0] != bvlcEncapsulated:
					continue
				}
				if c.WriteMessage(ctx, answer) != nil {
					break
				}
			}
			c.Abort()
		}
	}()
	return "wss://" + acc.Addr() + "/"
}

// The Error Details of a hub that refuses the connection reach stderr with their control
// characters escaped, in the error line, the causes and the debug lines.
func TestSCNAKDetailsAreEscaped(t *testing.T) {
	k := newSCPKI(t)
	hub := scriptedHub(t, k, false)
	for _, args := range [][]string{
		{},
		{"--format", "table"},
		{"--debug"},
		{"--format", "json", "--debug"},
	} {
		what := "sc connect " + strings.Join(args, " ")
		r := run(t, slices.Concat([]string{"sc", "connect"}, args, k.nodeArgs(hub))...).want(t, 4).errHas(t, escapedDeviceString)
		noControls(t, what, r.stderr)
		if slices.Contains(args, "json") {
			// JSON keeps the text as it is, escaped the way JSON does.
			if e := r.failure(t); e.Code != "sc_refused" || !strings.Contains(e.Message, "AHU\x1b[2J") {
				t.Errorf("%s: %+v", what, e)
			}
		}
	}
}

// A NAK that arrives once the node is connected is a debug line, with the same escapes.
func TestSCNAKDetailsAfterAdmissionAreEscaped(t *testing.T) {
	k := newSCPKI(t)
	hub := scriptedHub(t, k, true)
	r := run(t, append([]string{"read", "--debug", "--device", "vmac:020000000007", "--timeout", "1000", "--retries", "0", "av:1", "pv"}, k.nodeArgs(hub)...)...)
	if r.code == 0 {
		t.Fatalf("the read succeeded:\n%s", r.stdout)
	}
	r.errHas(t, escapedDeviceString)
	noControls(t, "read --debug", r.stderr)
}

// Messages of bacnetctl itself are one line too: the suggestions for an unknown command
// and several malformed environment variables.
func TestLocalErrorsAreOneLine(t *testing.T) {
	r := run(t, "serve").want(t, 2)
	if want := "error: unknown command \"serve\" for \"bacnetctl\"; Did you mean this? server\n"; r.stderr != want {
		t.Errorf("unknown command: %q, want %q", r.stderr, want)
	}
	// JSON keeps the message as it is.
	if e := run(t, "serve", "--format", "json").want(t, 2).failure(t); !strings.Contains(e.Message, "\n\nDid you mean this?\n\tserver") {
		t.Errorf("JSON message: %q", e.Message)
	}
	t.Setenv("BACNETCTL_TIMEOUT", "x")
	t.Setenv("BACNETCTL_RETRIES", "y")
	r = run(t, "version").want(t, 3).errHas(t, `BACNETCTL_TIMEOUT="x"`, `; BACNETCTL_RETRIES="y"`)
	if strings.Count(r.stderr, "\n") != 1 || strings.Contains(r.stderr, `\n`) {
		t.Errorf("environment: %q", r.stderr)
	}
}
