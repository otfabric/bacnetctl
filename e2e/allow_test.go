// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The built binary with an allow-list against the built simulated device: a listed
// service is sent, another one is refused with exit code 12 and the policy_denied
// error object (docs/exitcodes.md), and a malformed list is invalid input.
func TestAllowList(t *testing.T) {
	sim := startSim(t)
	if out := want(t, 0, "read", "--device", sim, "av:1", "pv", "--allow-confirmed-service", "read-property"); strings.TrimSpace(out) == "" {
		t.Fatal("read: no value")
	}
	out := want(t, 12, "write", "--device", sim, "av:1", "pv", "real:22", "--allow-confirmed-service", "read-property", "--format", "json")
	var e struct {
		Error struct {
			Kind, Code, Reason, Operation string
			Service                       struct {
				Choice    int
				Confirmed bool
			}
			Target struct{ Address string }
		}
	}
	decodeJSON(t, out, &e)
	if e.Error.Kind != "policy_denied" || e.Error.Code != "policy_denied" || e.Error.Reason != "policy_denied" ||
		e.Error.Operation != "write-property" || e.Error.Service.Choice != 15 || !e.Error.Service.Confirmed || e.Error.Target.Address != sim {
		t.Fatalf("error object: %+v\n%s", e.Error, out)
	}
	_, stderr, code := runSplit(t, "discover", "--target", sim, "--local-port", "0", "--allow-no-unconfirmed-services")
	if code != 12 || !strings.HasPrefix(stderr, "error: refused by the allow-list: who-is (unconfirmed service 8) to "+sim) {
		t.Fatalf("discover: exit %d\n%s", code, stderr)
	}
	file := filepath.Join(t.TempDir(), "allow.json")
	if err := os.WriteFile(file, []byte(`{"confirmed_services": ["read-property"], "no_unconfirmed_services": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want(t, 0, "read", "--device", sim, "av:1", "pv", "--allow-list-file", file)
	want(t, 12, "time", "sync", "--device", sim, "--allow-list-file", file)
	want(t, 3, "read", "--device", sim, "av:1", "pv", "--allow-confirmed-service", "who-is")
	want(t, 3, "read", "--device", sim, "av:1", "pv", "--allow-list-file", file+".missing")
}
