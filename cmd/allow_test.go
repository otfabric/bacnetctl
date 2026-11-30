// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/otfabric/bacnetctl/internal/bactest"
)

// policyError is the JSON error object of a request the allow-list refused.
type policyError struct {
	Error struct {
		Kind, Code, Message, Reason, Operation string
		Service                                *struct {
			Choice    int
			Confirmed bool
		}
		Target *struct {
			Address   string
			Network   *int
			MAC       string
			Broadcast bool
		}
	}
}

// refused fails the test unless the command exited 12 with a policy_denied error, which
// it returns.
func (r result) refused(t testing.TB) policyError {
	t.Helper()
	r.want(t, 12)
	var e policyError
	if err := json.Unmarshal([]byte(r.stdout), &e); err != nil {
		t.Fatalf("stdout is not a JSON error object: %v\n%s", err, r.stdout)
	}
	if e.Error.Kind != "policy_denied" || e.Error.Code != "policy_denied" || e.Error.Reason != "policy_denied" ||
		e.Error.Service == nil || e.Error.Target == nil || !strings.HasSuffix(e.Error.Message, "; nothing was sent") {
		t.Fatalf("error: %+v", e.Error)
	}
	return e
}

func TestAllowListRefuses(t *testing.T) {
	dev := bactest.Start(t)
	e := on(t, dev, "read", "av:1", "present-value", "--allow-no-confirmed-services", "--format", "json").refused(t)
	if e.Error.Operation != "read-property" || e.Error.Service.Choice != 12 || !e.Error.Service.Confirmed || e.Error.Target.Address != dev.Target() {
		t.Fatalf("read: %+v %+v %+v", e.Error, e.Error.Service, e.Error.Target)
	}
	// A listed service is sent; one that is not, of the same command, is not.
	on(t, dev, "read", "av:1", "present-value", "--allow-confirmed-service", "read-property").want(t, 0)
	e = on(t, dev, "read", "av:1", "present-value,object-name", "--allow-confirmed-service", "ReadProperty", "--format", "json").refused(t)
	if e.Error.Operation != "read-property-multiple" || e.Error.Service.Choice != 14 {
		t.Fatalf("rpm: %+v", e.Error)
	}
	// Writes: nothing reaches the device.
	before := dev.Count("write-property")
	e = on(t, dev, "write", "av:1", "present-value", "7", "--allow-confirmed-service", "read-property,14", "--format", "json").refused(t)
	if e.Error.Operation != "write-property" || dev.Count("write-property") != before {
		t.Fatalf("write: %+v, %d writes", e.Error, dev.Count("write-property")-before)
	}
	// Unconfirmed: the kind without a list is not restricted.
	e = on(t, dev, "time", "sync", "--allow-no-unconfirmed-services", "--format", "json").refused(t)
	if e.Error.Operation != "time-synchronization" || e.Error.Service.Confirmed || e.Error.Service.Choice != 6 {
		t.Fatalf("time sync: %+v", e.Error)
	}
	if _, ok := dev.TimeSync(); ok {
		t.Fatal("the time synchronization reached the device")
	}
	on(t, dev, "time", "sync", "--allow-no-confirmed-services").want(t, 0)
	// A listed service still needs its operation class: --yes-i-am-sure.
	on(t, dev, "reinitialize", "warmstart", "--allow-confirmed-service", "reinitialize-device").want(t, 2)
	e = on(t, dev, "reinitialize", "warmstart", "--yes-i-am-sure", "--allow-confirmed-service", "read-property", "--format", "json").refused(t)
	if e.Error.Operation != "reinitialize-device" {
		t.Fatalf("reinitialize: %+v", e.Error)
	}
	if _, ok := dev.Reinitialized(); ok {
		t.Fatal("the reinitialization reached the device")
	}
	// Discovery: a broadcast Who-Is the list refuses, and a refused read of a found device
	// is a failed part of the result (exit 7).
	base := []string{"discover", "--target", dev.Target(), "--local-port", "0"}
	e = run(t, append(base, "--allow-unconfirmed-service", "who-has", "--format", "json")...).refused(t)
	if e.Error.Operation != "who-is" || e.Error.Target.Address != dev.Target() {
		t.Fatalf("discover: %+v", e.Error)
	}
	r := run(t, append(base, "--names", "--allow-no-confirmed-services", "--format", "json")...).want(t, 7)
	if !strings.Contains(r.stdout, `"reason": "policy_denied"`) || !strings.Contains(r.stdout, `"operation": "read-property-multiple"`) {
		t.Fatalf("discover --names:\n%s", r.stdout)
	}
	// Text: one error line.
	r = on(t, dev, "read", "av:1", "present-value", "--allow-no-confirmed-services").want(t, 12).silent(t)
	if !strings.HasPrefix(r.stderr, "error: refused by the allow-list: read-property (confirmed service 12) to "+dev.Target()) {
		t.Fatalf("text: %q", r.stderr)
	}
}

// Each command runs with an allow-list of the services the README lists for it.
func TestAllowListOfEachCommand(t *testing.T) {
	dev := bactest.Start(t)
	in := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(in, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args  []string
		allow []string
	}{
		{[]string{"read", "av:1", "present-value"}, []string{"--allow-confirmed-service", "read-property"}},
		{[]string{"read", "av:1", "present-value,object-name"}, []string{"--allow-confirmed-service", "read-property-multiple"}},
		{[]string{"write", "av:1", "present-value", "real:22.5"}, []string{"--allow-confirmed-service", "write-property"}},
		{[]string{"write", "av:1", "present-value", "22"}, []string{"--allow-confirmed-service", "read-property,write-property"}},
		{[]string{"write", "av:1", "present-value", "real:22.5", "av:1", "description", "string:x"}, []string{"--allow-confirmed-service", "write-property-multiple"}},
		{[]string{"release", "av:1", "--priority", "8"}, []string{"--allow-confirmed-service", "write-property"}},
		{[]string{"objects"}, []string{"--allow-confirmed-service", "read-property,read-property-multiple"}},
		{[]string{"describe", "ai:1"}, []string{"--allow-confirmed-service", "read-property-multiple"}},
		{[]string{"device"}, []string{"--allow-confirmed-service", "read-property,read-property-multiple"}},
		{[]string{"alarms"}, []string{"--allow-confirmed-service", "get-event-information"}},
		{[]string{"create", "bv:40"}, []string{"--allow-confirmed-service", "create-object"}},
		{[]string{"delete", "bv:40", "--yes-i-am-sure"}, []string{"--allow-confirmed-service", "delete-object"}},
		{[]string{"file", "get", "file:1", "--output", filepath.Join(t.TempDir(), "f")}, []string{"--allow-confirmed-service", "atomic-read-file"}},
		{[]string{"monitor", "ai:1", "--duration", "1"}, []string{"--allow-confirmed-service", "subscribe-cov", "--allow-no-unconfirmed-services"}},
		{[]string{"time", "sync", "--utc"}, []string{"--allow-unconfirmed-service", "utc-time-synchronization", "--allow-no-confirmed-services"}},
		{[]string{"comm-control", "enable", "--yes-i-am-sure"}, []string{"--allow-confirmed-service", "device-communication-control"}},
		{[]string{"reinitialize", "warmstart", "--yes-i-am-sure"}, []string{"--allow-confirmed-service", "20"}},
		{[]string{"ack", "ai:2", "--state", "fault", "--sequence", "0"}, []string{"--allow-confirmed-service", "acknowledge-alarm"}},
		{[]string{"ack", "analog-input:2", "--source", "J. Smith"}, []string{"--allow-confirmed-service", "read-property,acknowledge-alarm"}},
		{[]string{"file", "put", "file:1", "--input", in}, []string{"--allow-confirmed-service", "atomic-write-file"}},
	} {
		r := on(t, dev, append(c.args, c.allow...)...)
		if r.code != 0 {
			t.Errorf("%v with %v: exit %d\n%s%s", c.args, c.allow, r.code, r.stdout, r.stderr)
		}
	}
	run(t, "discover", "--target", dev.Target(), "--local-port", "0", "--allow-unconfirmed-service", "who-is", "--allow-no-confirmed-services").want(t, 0).has(t, "1 device found")
	run(t, "whohas", "--name", "Fan Enable", "--target", dev.Target(), "--local-port", "0", "--allow-unconfirmed-service", "who-has").want(t, 0)
	s := startServer(t, "--config", filepath.Join("..", "internal", "bac", "testdata", "device-server-v1.json"), "--format", "text")
	run(t, "trend", "--device", s.addr, "tl:1", "--allow-confirmed-service", "read-range").want(t, 0).has(t, "9")
	s.stop(t).want(t, 0)
}

func TestAllowListFile(t *testing.T) {
	dev := bactest.Start(t)
	dir := t.TempDir()
	file := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ok := file("ok.json", `{"confirmed_services": ["read-property", 14], "unconfirmed_services": ["who-is", "0x07"]}`+"\n")
	on(t, dev, "read", "av:1", "present-value,object-name", "--allow-list-file", ok).want(t, 0)
	e := on(t, dev, "write", "av:1", "present-value", "5", "--allow-list-file", ok, "--format", "json").refused(t)
	if e.Error.Operation != "write-property" {
		t.Fatalf("write: %+v", e.Error)
	}
	none := file("none.json", `{"no_confirmed_services": true}`)
	on(t, dev, "read", "av:1", "present-value", "--allow-list-file", none, "--format", "json").refused(t)
	on(t, dev, "time", "sync", "--allow-list-file", none).want(t, 0)

	for name, s := range map[string]string{
		"empty":      ``,
		"not json":   `[`,
		"unknown":    `{"confirmed_services": ["read-property"], "x": 1}`,
		"trailing":   `{"confirmed_services": ["read-property"]} {}`,
		"nothing":    `{}`,
		"empty list": `{"confirmed_services": []}`,
		"both":       `{"confirmed_services": ["read-property"], "no_confirmed_services": true}`,
		"both u":     `{"unconfirmed_services": ["who-is"], "no_unconfirmed_services": true}`,
		"empty u":    `{"unconfirmed_services": []}`,
		"bad name":   `{"confirmed_services": ["who-is"]}`,
		"bad u name": `{"unconfirmed_services": ["read-property"]}`,
		"bad number": `{"confirmed_services": [256]}`,
		"bad type":   `{"confirmed_services": [true]}`,
		"no list":    `{"confirmed_services": "read-property"}`,
		"large":      `{"confirmed_services": ["` + strings.Repeat("x", 70000) + `"]}`,
	} {
		r := on(t, dev, "read", "av:1", "present-value", "--allow-list-file", file("bad.json", s), "--format", "json").want(t, 3)
		if f := r.failure(t); f.Code != "invalid_config" {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if f := on(t, dev, "read", "av:1", "present-value", "--allow-list-file", filepath.Join(dir, "missing.json"), "--format", "json").want(t, 3).failure(t); f.Code != "input_file_open_failed" {
		t.Errorf("missing: %+v", f)
	}
	if f := on(t, dev, "read", "av:1", "present-value", "--allow-list-file", dir, "--format", "json").want(t, 3).failure(t); f.Code != "input_file_open_failed" {
		t.Errorf("directory: %+v", f)
	}
}

// Malformed allow-list flags are invalid input (exit 3), refused before anything is sent.
func TestAllowListFlagErrors(t *testing.T) {
	dev := bactest.Start(t)
	for name, args := range map[string][]string{
		"unknown":       {"--allow-confirmed-service", "nope"},
		"wrong kind":    {"--allow-unconfirmed-service", "read-property"},
		"too large":     {"--allow-confirmed-service", "256"},
		"empty":         {"--allow-confirmed-service", ""},
		"empty u":       {"--allow-unconfirmed-service", ""},
		"both":          {"--allow-confirmed-service", "read-property", "--allow-no-confirmed-services"},
		"both u":        {"--allow-unconfirmed-service", "who-is", "--allow-no-unconfirmed-services"},
		"file and list": {"--allow-list-file", "x.json", "--allow-no-confirmed-services"},
	} {
		r := on(t, dev, append([]string{"write", "av:1", "present-value", "9", "--format", "json"}, args...)...).want(t, 3)
		if f := r.failure(t); f.Code != "invalid_input" {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if n := dev.Count("write-property"); n != 0 {
		t.Fatalf("%d writes reached the device", n)
	}
}
