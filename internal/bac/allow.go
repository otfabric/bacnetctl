// SPDX-License-Identifier: MIT

package bac

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/errs"
	bacnet "github.com/otfabric/go-bacnet"
	"github.com/otfabric/go-bacnet/apdu"
	"github.com/otfabric/go-bacnet/client"
)

// The allow-list of an invocation is go-bacnet's: client.WithAllowedConfirmedServices
// and client.WithAllowedUnconfirmedServices, a list of service choices of each kind
// that the client may send. bacnetctl adds no rule of its own; it builds the lists from
// the command line. A kind without a list is not restricted, as in go-bacnet.

// confirmedServices and unconfirmedServices name the service choices go-bacnet has a
// constant for, by the names of BACnetServicesSupported.
var (
	confirmedServices = map[uint8]string{
		apdu.ServiceAcknowledgeAlarm:                 "acknowledge-alarm",
		apdu.ServiceConfirmedCOVNotification:         "confirmed-cov-notification",
		apdu.ServiceConfirmedEventNotification:       "confirmed-event-notification",
		apdu.ServiceGetAlarmSummary:                  "get-alarm-summary",
		apdu.ServiceGetEnrollmentSummary:             "get-enrollment-summary",
		apdu.ServiceSubscribeCOV:                     "subscribe-cov",
		apdu.ServiceAtomicReadFile:                   "atomic-read-file",
		apdu.ServiceAtomicWriteFile:                  "atomic-write-file",
		apdu.ServiceAddListElement:                   "add-list-element",
		apdu.ServiceRemoveListElement:                "remove-list-element",
		apdu.ServiceCreateObject:                     "create-object",
		apdu.ServiceDeleteObject:                     "delete-object",
		apdu.ServiceReadProperty:                     "read-property",
		apdu.ServiceReadPropertyMultiple:             "read-property-multiple",
		apdu.ServiceWriteProperty:                    "write-property",
		apdu.ServiceWritePropertyMultiple:            "write-property-multiple",
		apdu.ServiceDeviceCommunicationControl:       "device-communication-control",
		apdu.ServiceConfirmedPrivateTransfer:         "confirmed-private-transfer",
		apdu.ServiceConfirmedTextMessage:             "confirmed-text-message",
		apdu.ServiceReinitializeDevice:               "reinitialize-device",
		apdu.ServiceVTOpen:                           "vt-open",
		apdu.ServiceVTClose:                          "vt-close",
		apdu.ServiceVTData:                           "vt-data",
		apdu.ServiceReadRange:                        "read-range",
		apdu.ServiceLifeSafetyOperation:              "life-safety-operation",
		apdu.ServiceSubscribeCOVProperty:             "subscribe-cov-property",
		apdu.ServiceGetEventInformation:              "get-event-information",
		apdu.ServiceSubscribeCOVPropertyMultiple:     "subscribe-cov-property-multiple",
		apdu.ServiceConfirmedCOVNotificationMultiple: "confirmed-cov-notification-multiple",
		apdu.ServiceConfirmedAuditNotification:       "confirmed-audit-notification",
		apdu.ServiceAuditLogQuery:                    "audit-log-query",
	}
	unconfirmedServices = map[uint8]string{
		apdu.ServiceIAm:                                "i-am",
		apdu.ServiceIHave:                              "i-have",
		apdu.ServiceUnconfirmedCOV:                     "unconfirmed-cov-notification",
		apdu.ServiceUnconfirmedEventNotification:       "unconfirmed-event-notification",
		apdu.ServiceUnconfirmedPrivateTransfer:         "unconfirmed-private-transfer",
		apdu.ServiceUnconfirmedTextMessage:             "unconfirmed-text-message",
		apdu.ServiceTimeSynchronization:                "time-synchronization",
		apdu.ServiceWhoHas:                             "who-has",
		apdu.ServiceWhoIs:                              "who-is",
		apdu.ServiceUTCTimeSynchronization:             "utc-time-synchronization",
		apdu.ServiceWriteGroup:                         "write-group",
		apdu.ServiceUnconfirmedCOVNotificationMultiple: "unconfirmed-cov-notification-multiple",
		apdu.ServiceUnconfirmedAuditNotification:       "unconfirmed-audit-notification",
		apdu.ServiceWhoAmI:                             "who-am-i",
		apdu.ServiceYouAre:                             "you-are",
	}
)

// ServiceName names a service choice of a kind: its name, or
// "confirmed-service-N" / "unconfirmed-service-N".
func ServiceName(confirmed bool, choice uint8) string {
	names, kind := unconfirmedServices, "unconfirmed"
	if confirmed {
		names, kind = confirmedServices, "confirmed"
	}
	if n, ok := names[choice]; ok {
		return n
	}
	return fmt.Sprintf("%s-service-%d", kind, choice)
}

// fold is a service name compared without case, hyphens and underscores, so that
// read-property, readProperty and ReadProperty name the same service.
func fold(s string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(strings.TrimSpace(s)))
}

// parseService parses a service of a kind: its name or its choice, 0-255 (decimal or 0x
// hex).
func parseService(confirmed bool, s string) (uint8, error) {
	names, kind := unconfirmedServices, "unconfirmed"
	if confirmed {
		names, kind = confirmedServices, "confirmed"
	}
	if n, err := strconv.ParseUint(strings.TrimSpace(s), 0, 8); err == nil {
		return uint8(n), nil
	}
	f := fold(s)
	for choice, name := range names {
		if fold(name) == f {
			return choice, nil
		}
	}
	return 0, fmt.Errorf("%q is no %s service: a name such as %s, or a service choice 0-255", s, kind, map[bool]string{true: "read-property", false: "who-is"}[confirmed])
}

// allowList is the allow-list of an invocation: the services of each kind; nil leaves
// that kind unrestricted, an empty list allows none of it.
type allowList struct {
	confirmed, unconfirmed []uint8
}

// The flag names of the allow-list.
const (
	flagAllowConfirmed     = "--allow-confirmed-service"
	flagAllowUnconfirmed   = "--allow-unconfirmed-service"
	flagAllowNoConfirmed   = "--allow-no-confirmed-services"
	flagAllowNoUnconfirmed = "--allow-no-unconfirmed-services"
	flagAllowListFile      = "--allow-list-file"
)

// allowInvalid is the error of an allow-list that cannot be used: nothing was sent.
func allowInvalid(code string, format string, a ...any) error {
	msg := fmt.Sprintf(format, a...)
	return errs.InvalidInput(code, "invalid input: "+msg, errors.New(msg))
}

// parseKind parses the list of one kind given by flags: nil without the flags, an empty
// list with the "none" flag.
func parseKind(confirmed bool, values []string, none bool, flag, noneFlag string) ([]uint8, error) {
	switch {
	case none && values != nil:
		return nil, allowInvalid(errs.CodeInvalidInput, "%s and %s exclude each other", flag, noneFlag)
	case none:
		return []uint8{}, nil
	case values == nil:
		return nil, nil
	case len(values) == 0:
		return nil, allowInvalid(errs.CodeInvalidInput, "%s names no service (%s allows none)", flag, noneFlag)
	}
	out := make([]uint8, 0, len(values))
	for _, v := range values {
		c, err := parseService(confirmed, v)
		if err != nil {
			return nil, allowInvalid(errs.CodeInvalidInput, "%s: %v", flag, err)
		}
		out = append(out, c)
	}
	return out, nil
}

// parseAllowList returns the allow-list of cfg: nil without any allow-list flag.
func parseAllowList(cfg *config.SocketConfig) (*allowList, error) {
	flags := cfg.AllowConfirmed != nil || cfg.AllowUnconfirmed != nil || cfg.AllowNoConfirmed || cfg.AllowNoUnconfirmed
	if cfg.AllowListFile != "" {
		if flags {
			return nil, allowInvalid(errs.CodeInvalidInput, "%s excludes the other allow-list flags: put the whole allow-list in the file", flagAllowListFile)
		}
		return readAllowFile(cfg.AllowListFile)
	}
	if !flags {
		return nil, nil
	}
	c, err := parseKind(true, cfg.AllowConfirmed, cfg.AllowNoConfirmed, flagAllowConfirmed, flagAllowNoConfirmed)
	if err != nil {
		return nil, err
	}
	u, err := parseKind(false, cfg.AllowUnconfirmed, cfg.AllowNoUnconfirmed, flagAllowUnconfirmed, flagAllowNoUnconfirmed)
	if err != nil {
		return nil, err
	}
	return &allowList{confirmed: c, unconfirmed: u}, nil
}

// allowFile is the JSON form of the allow-list (--allow-list-file).
type allowFile struct {
	ConfirmedServices     *[]fileService `json:"confirmed_services"`
	UnconfirmedServices   *[]fileService `json:"unconfirmed_services"`
	NoConfirmedServices   bool           `json:"no_confirmed_services"`
	NoUnconfirmedServices bool           `json:"no_unconfirmed_services"`
}

// fileService is a service of the file: a name, or a service choice as a number or a
// string.
type fileService string

func (s *fileService) UnmarshalJSON(b []byte) error {
	var n uint8
	if err := json.Unmarshal(b, &n); err == nil {
		*s = fileService(strconv.Itoa(int(n)))
		return nil
	}
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return fmt.Errorf("service %s: a name or a service choice 0-255", b)
	}
	*s = fileService(str)
	return nil
}

// maxAllowFile bounds the allow-list file: a list of at most 256 services of each kind
// is a few KiB.
const maxAllowFile = 64 << 10

// readAllowFile reads the allow-list of --allow-list-file.
func readAllowFile(path string) (*allowList, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, allowInvalid(errs.CodeInputFileOpenFailed, "%s: %v", flagAllowListFile, err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxAllowFile+1))
	if err != nil {
		return nil, allowInvalid(errs.CodeInputFileOpenFailed, "%s: %v", flagAllowListFile, err)
	}
	bad := func(format string, a ...any) error {
		return allowInvalid(errs.CodeInvalidConfig, "%s %s: %s", flagAllowListFile, path, fmt.Sprintf(format, a...))
	}
	if len(b) > maxAllowFile {
		return nil, bad("larger than %d octets", maxAllowFile)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var af allowFile
	if err := dec.Decode(&af); err != nil {
		return nil, bad("%v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, bad("data after the allow-list")
	}
	kind := func(confirmed bool, list *[]fileService, none bool, field, noneField string) ([]uint8, error) {
		switch {
		case none && list != nil:
			return nil, bad("%s and %s exclude each other", field, noneField)
		case none:
			return []uint8{}, nil
		case list == nil:
			return nil, nil
		case len(*list) == 0:
			return nil, bad("%s is empty: to allow none, set %s", field, noneField)
		}
		out := make([]uint8, 0, len(*list))
		for _, s := range *list {
			c, err := parseService(confirmed, string(s))
			if err != nil {
				return nil, bad("%s: %v", field, err)
			}
			out = append(out, c)
		}
		return out, nil
	}
	l := &allowList{}
	if l.confirmed, err = kind(true, af.ConfirmedServices, af.NoConfirmedServices, "confirmed_services", "no_confirmed_services"); err != nil {
		return nil, err
	}
	if l.unconfirmed, err = kind(false, af.UnconfirmedServices, af.NoUnconfirmedServices, "unconfirmed_services", "no_unconfirmed_services"); err != nil {
		return nil, err
	}
	if l.confirmed == nil && l.unconfirmed == nil {
		return nil, bad("restricts nothing: give confirmed_services or unconfirmed_services (or no_… to allow none)")
	}
	return l, nil
}

// options are the client options of the allow-list, with an observer that records the
// refusals for the error of the command. overSC says that the client runs over BACnet/SC,
// where a refusal names its destination as a VMAC.
func (l *allowList) options(overSC bool) []client.Option {
	if l == nil {
		return nil
	}
	observe := observeRefusal
	if overSC {
		observe = observeRefusalSC
	}
	opts := []client.Option{client.WithObserver(observe)}
	if l.confirmed != nil {
		opts = append(opts, client.WithAllowedConfirmedServices(l.confirmed...))
	}
	if l.unconfirmed != nil {
		opts = append(opts, client.WithAllowedUnconfirmedServices(l.unconfirmed...))
	}
	return opts
}

// refusals are the requests the allow-lists refused, by the error the call returned:
// the observer reports the request on the goroutine of the call, before the call
// returns the error, so that WrapError finds it. At most maxRefusals are kept.
var refusals struct {
	mu sync.Mutex
	m  map[error]refusal
}

// refusal is a request the allow-list refused, and whether it was to go over BACnet/SC.
type refusal struct {
	client.OutboundRequest
	sc bool
}

const maxRefusals = 64

// observeRefusal records a FactSendRefused of a client over BACnet/IP.
func observeRefusal(f client.Fact) { recordRefusal(f, false) }

// observeRefusalSC records a FactSendRefused of a client over BACnet/SC.
func observeRefusalSC(f client.Fact) { recordRefusal(f, true) }

func recordRefusal(f client.Fact, overSC bool) {
	if f.Kind != client.FactSendRefused || f.Err == nil {
		return
	}
	refusals.mu.Lock()
	defer refusals.mu.Unlock()
	if refusals.m == nil || len(refusals.m) >= maxRefusals {
		refusals.m = map[error]refusal{}
	}
	refusals.m[f.Err] = refusal{OutboundRequest: f.Outbound, sc: overSC}
}

// refusalOf returns the request of a refusal err wraps.
func refusalOf(err error) (refusal, bool) {
	refusals.mu.Lock()
	defer refusals.mu.Unlock()
	var found refusal
	var ok bool
	var walk func(error)
	walk = func(e error) {
		for e != nil && !ok {
			// A map lookup with an error whose type cannot be compared panics.
			if reflect.TypeOf(e).Comparable() {
				if r, hit := refusals.m[e]; hit {
					found, ok = r, true
					return
				}
			}
			if multi, isMulti := e.(interface{ Unwrap() []error }); isMulti {
				for _, x := range multi.Unwrap() {
					walk(x)
				}
				return
			}
			e = errors.Unwrap(e)
		}
	}
	walk(err)
	return found, ok
}

// policyDenied is the typed error of a request the allow-list refused.
func policyDenied(err error) *errs.Error {
	r, ok := refusalOf(err)
	if !ok {
		return errs.New(errs.KindPolicyDenied, errs.CodePolicyDenied, fmt.Sprintf("refused by the allow-list: %v; nothing was sent", err), err)
	}
	t := &errs.PolicyTarget{Broadcast: r.Broadcast}
	to := ""
	if r.Destination.IsValid() {
		t.Address = addrText(r.Destination, r.sc)
		to = " to " + t.Address
	}
	if s := r.Address.Scope(); s == bacnet.AddressRemoteStation || s == bacnet.AddressRemoteBroadcast {
		n := r.Address.Network()
		t.Network, t.MAC = &n, r.Address.MAC().String()
		to += fmt.Sprintf(" (network %d", n)
		if t.MAC != "" {
			to += ", MAC " + t.MAC
		}
		to += ")"
	}
	if r.Broadcast {
		to += " as a broadcast"
	}
	kind := "unconfirmed"
	if r.Confirmed {
		kind = "confirmed"
	}
	name := ServiceName(r.Confirmed, r.Service)
	e := errs.New(errs.KindPolicyDenied, errs.CodePolicyDenied,
		fmt.Sprintf("refused by the allow-list: %s (%s service %d)%s; nothing was sent", name, kind, r.Service, to), err)
	e.Policy = &errs.Policy{
		Operation: name,
		Service:   errs.PolicyService{Choice: r.Service, Confirmed: r.Confirmed},
		Target:    t,
	}
	return e
}
