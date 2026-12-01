// SPDX-License-Identifier: MIT

package types

import (
	"strings"
	"testing"
)

func TestSCRecords(t *testing.T) {
	peer := &SCPeer{VMAC: "vmac:020102030405", DeviceUUID: "6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa", RemoteAddress: "127.0.0.1:5\x1b",
		Certificate:  &SCCertificate{Subject: "CN=node\x07", Issuer: "CN=ca", NotAfter: "2030-01-01T00:00:00Z", SHA256: "ab"},
		Capabilities: &SCCapabilities{Hello: true, IdentityRelay: true}}
	for _, tc := range []struct {
		r    *SCHubRecord
		want []string
	}{
		{&SCHubRecord{Timestamp: "2026-12-01T10:00:00.000Z", Event: SCHubListening, Address: "127.0.0.1:4443", VMAC: "vmac:02aabbccddee", DeviceUUID: "u"},
			[]string{"listening", "on 127.0.0.1:4443", "vmac vmac:02aabbccddee", "uuid u"}},
		{&SCHubRecord{Timestamp: "2026-12-01T10:00:00.000Z", Event: SCHubAdmitted, Connection: 7, Peer: peer, Gap: true},
			[]string{"connection 7", "vmac:020102030405", "from 127.0.0.1:5", `"CN=node\a"`, "Hello, identity relay", "(records were lost before this one)"}},
		{&SCHubRecord{Timestamp: "2026-12-01T10:00:00.000Z", Event: SCHubClosed, Connection: 7, Peer: &SCPeer{}, Error: "sc: disconnected by peer"},
			[]string{"closed", "connection 7", "sc: disconnected by peer"}},
	} {
		text, _ := tc.r.MarshalTextOutput()
		row := strings.Join(tc.r.TableRows()[0], " ")
		for _, w := range tc.want {
			if !strings.Contains(text, w) || !strings.Contains(row, w) {
				t.Errorf("%q / %q lacks %q", text, row, w)
			}
		}
		if strings.ContainsAny(text, "\x1b\x07") {
			t.Errorf("control characters in %q", text)
		}
	}
	if h := (&SCHubRecord{}).TableHeaders(); len(h) != 3 {
		t.Errorf("headers %v", h)
	}
	s := SCHubSummary{Address: "127.0.0.1:4443", Admitted: 1, Records: 3, Dropped: 2, Duration: 1500}.String()
	if !strings.Contains(s, "1 connection admitted") || !strings.Contains(s, "2 not printed") {
		t.Errorf("summary %q", s)
	}
	for c, want := range map[SCCapabilities]string{{}: "no Hello option", {Hello: true}: "Hello", {Hello: true, IdentityRelay: true}: "Hello, identity relay"} {
		if got := c.text(); got != want {
			t.Errorf("%+v: %q", c, got)
		}
	}
	res := &SCConnectResult{Hub: "wss://h/", VMAC: "vmac:02aabbccddee", Status: "failover", Peer: peer, DurationMS: 12.34}
	text, _ := res.MarshalTextOutput()
	for _, w := range []string{"Connection:", "failover", "Hub capabilities:", "Certificate SHA-256:", "12.3 ms"} {
		if !strings.Contains(text, w) {
			t.Errorf("connect text lacks %q:\n%s", w, text)
		}
	}
	if rows := res.TableRows(); len(rows) < 8 || res.TableHeaders()[0] != "PROPERTY" {
		t.Errorf("connect rows %v", rows)
	}
}
