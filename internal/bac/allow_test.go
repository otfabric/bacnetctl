// SPDX-License-Identifier: MIT

package bac

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/errs"
	bacnet "github.com/otfabric/go-bacnet"
	"github.com/otfabric/go-bacnet/bip"
	"github.com/otfabric/go-bacnet/client"
)

func TestServiceNames(t *testing.T) {
	for _, c := range []struct {
		confirmed bool
		choice    uint8
		want      string
	}{
		{true, 12, "read-property"}, {true, 13, "confirmed-service-13"}, {true, 255, "confirmed-service-255"},
		{false, 8, "who-is"}, {false, 99, "unconfirmed-service-99"},
	} {
		if got := ServiceName(c.confirmed, c.choice); got != c.want {
			t.Errorf("%v %d: %q", c.confirmed, c.choice, got)
		}
	}
	// Every name parses back to its choice, in any of the spellings.
	for _, kind := range []bool{true, false} {
		names := unconfirmedServices
		if kind {
			names = confirmedServices
		}
		for choice, name := range names {
			var camel strings.Builder
			for w := range strings.SplitSeq(name, "-") {
				camel.WriteString(strings.ToUpper(w[:1]) + w[1:])
			}
			for _, s := range []string{name, strings.ToUpper(name), strings.ReplaceAll(name, "-", "_"), camel.String(), fmt.Sprint(choice), fmt.Sprintf("0x%x", choice)} {
				if got, err := parseService(kind, s); err != nil || got != choice {
					t.Errorf("%v %q: %d %v", kind, s, got, err)
				}
			}
		}
	}
	for _, c := range []struct {
		confirmed bool
		s         string
	}{{true, "who-is"}, {false, "read-property"}, {true, "256"}, {true, ""}, {false, "-1"}} {
		if _, err := parseService(c.confirmed, c.s); err == nil {
			t.Errorf("%v %q accepted", c.confirmed, c.s)
		}
	}
}

func TestParseAllowList(t *testing.T) {
	l, err := parseAllowList(&config.SocketConfig{})
	if l != nil || err != nil {
		t.Fatalf("no flags: %+v %v", l, err)
	}
	if l.options(false) != nil {
		t.Fatal("no list: options")
	}
	l, err = parseAllowList(&config.SocketConfig{AllowConfirmed: []string{"read-property", "14"}, AllowNoUnconfirmed: true})
	if err != nil || !slices.Equal(l.confirmed, []uint8{12, 14}) || l.unconfirmed == nil || len(l.unconfirmed) != 0 {
		t.Fatalf("lists: %+v %v", l, err)
	}
	if n := len(l.options(false)); n != 3 {
		t.Fatalf("%d options, want observer and two lists", n)
	}
	l, err = parseAllowList(&config.SocketConfig{AllowUnconfirmed: []string{"who-is"}})
	if err != nil || l.confirmed != nil || !slices.Equal(l.unconfirmed, []uint8{8}) || len(l.options(false)) != 2 {
		t.Fatalf("unconfirmed only: %+v %v", l, err)
	}
	l, err = parseAllowList(&config.SocketConfig{AllowNoConfirmed: true})
	if err != nil || l.confirmed == nil || len(l.confirmed) != 0 || l.unconfirmed != nil {
		t.Fatalf("no confirmed: %+v %v", l, err)
	}
	// Open checks the list before it opens a socket.
	s, err := Open(t.Context(), &config.SocketConfig{AllowConfirmed: []string{"who-is"}}, nil)
	if s != nil || err == nil || errs.ExitCodeForKind(mustKind(t, err)) != 3 {
		t.Fatalf("Open with a bad list: %v %v", s, err)
	}
}

func TestRefusalOf(t *testing.T) {
	base := fmt.Errorf("%w: service 8", client.ErrServiceNotAllowed)
	out := client.OutboundRequest{Service: 8, Destination: bip.NewEndpoint(netip.MustParseAddrPort("10.0.0.255:47808")), Broadcast: true,
		Address: bacnet.RemoteBroadcast(7)}
	observeRefusal(client.Fact{Kind: client.FactDecided, Err: base})
	observeRefusal(client.Fact{Kind: client.FactSendRefused})
	if _, ok := refusalOf(base); ok {
		t.Fatal("a fact of another kind, or without an error, was recorded")
	}
	observeRefusal(client.Fact{Kind: client.FactSendRefused, Outbound: out, Err: base})
	for _, err := range []error{
		base,
		fmt.Errorf("discover: %w", base),
		errors.Join(uncomparable{[]int{1}}, fmt.Errorf("x: %w", base)),
	} {
		if r, ok := refusalOf(err); !ok || r.OutboundRequest != out || r.sc {
			t.Fatalf("%v: %+v %v", err, r, ok)
		}
	}
	if _, ok := refusalOf(uncomparable{[]int{1}}); ok {
		t.Fatal("found for an uncomparable error")
	}
	e := policyDenied(base)
	if e.Policy == nil || e.Policy.Operation != "who-is" || e.Policy.Service.Confirmed || e.Policy.Target.Address != "10.0.0.255:47808" ||
		e.Policy.Target.Network == nil || *e.Policy.Target.Network != 7 || e.Policy.Target.MAC != "" || !e.Policy.Target.Broadcast ||
		!strings.Contains(e.Message, "who-is (unconfirmed service 8) to 10.0.0.255:47808 (network 7) as a broadcast") {
		t.Fatalf("broadcast: %+v %+v", e, e.Policy)
	}
	// A device behind a router.
	routed := fmt.Errorf("%w: ReadProperty", client.ErrServiceNotAllowed)
	observeRefusal(client.Fact{Kind: client.FactSendRefused, Err: routed, Outbound: client.OutboundRequest{Confirmed: true, Service: 12,
		Destination: bip.NewEndpoint(netip.MustParseAddrPort("10.0.0.1:47808")), Address: bacnet.RemoteStation(5, bacnet.MustMAC([]byte{0x0a}))}})
	if e := policyDenied(routed); e.Policy.Target.MAC != "0a" || *e.Policy.Target.Network != 5 ||
		!strings.Contains(e.Message, "read-property (confirmed service 12) to 10.0.0.1:47808 (network 5, MAC 0a); nothing was sent") {
		t.Fatalf("routed: %+v", e)
	}
	// No destination.
	bare := fmt.Errorf("%w: service 6", client.ErrServiceNotAllowed)
	observeRefusal(client.Fact{Kind: client.FactSendRefused, Err: bare, Outbound: client.OutboundRequest{Service: 6}})
	if e := policyDenied(bare); e.Policy.Target.Address != "" || !strings.HasSuffix(e.Message, "(unconfirmed service 6); nothing was sent") {
		t.Fatalf("bare: %+v", e)
	}
	// A refusal not recorded: the error without its request.
	unknown := policyDenied(fmt.Errorf("%w: other", client.ErrServiceNotAllowed))
	if unknown.Policy != nil || unknown.Kind != errs.KindPolicyDenied || unknown.Code != errs.CodePolicyDenied {
		t.Fatalf("unknown: %+v", unknown)
	}
	if got := WrapError(fmt.Errorf("read: %w", base)); errs.ExitCodeForKind(mustKind(t, got)) != 12 {
		t.Fatalf("WrapError: %v", got)
	}
	// The table is bounded.
	for i := range maxRefusals + 1 {
		observeRefusal(client.Fact{Kind: client.FactSendRefused, Err: fmt.Errorf("e%d", i)})
	}
	refusals.mu.Lock()
	n := len(refusals.m)
	refusals.mu.Unlock()
	if n > maxRefusals {
		t.Fatalf("%d refusals kept", n)
	}
}

func mustKind(t *testing.T, err error) errs.Kind {
	t.Helper()
	e, ok := errs.As(err)
	if !ok {
		t.Fatalf("untyped %v", err)
	}
	return e.Kind
}

// uncomparable is an error whose type cannot be a map key.
type uncomparable struct{ s []int }

func (uncomparable) Error() string { return "uncomparable" }
