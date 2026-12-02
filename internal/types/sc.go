// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"
)

// ---- BACnet/SC ----

// SCUUIDResult is the output of `sc uuid`: a new Device UUID.
type SCUUIDResult struct {
	UUID string `json:"uuid"`
}

// TableHeaders implements format.TableMarshaler.
func (r *SCUUIDResult) TableHeaders() []string { return []string{"UUID"} }

// TableRows implements format.TableMarshaler.
func (r *SCUUIDResult) TableRows() [][]string { return [][]string{{r.UUID}} }

// MarshalTextOutput implements format.TextMarshaler.
func (r *SCUUIDResult) MarshalTextOutput() (string, error) { return r.UUID, nil }

// SCCapabilities are the capabilities a peer announced in the Hello header option of its
// Connect-Request or Connect-Accept (ANSI/ASHRAE 135-2024 AB.2.3.1.2). Both are false for
// a peer that sent no Hello option.
type SCCapabilities struct {
	// Hello is whether the peer sent a well-formed Hello option.
	Hello bool `json:"hello"`
	// IdentityRelay is the identity-relay bit of that option.
	IdentityRelay bool `json:"identity_relay"`
}

func (c SCCapabilities) text() string {
	if !c.Hello {
		return "no Hello option"
	}
	if c.IdentityRelay {
		return "Hello, identity relay"
	}
	return "Hello"
}

// SCCertificate is the operational certificate a peer presented.
type SCCertificate struct {
	Subject  string `json:"subject"`
	Issuer   string `json:"issuer"`
	NotAfter string `json:"not_after"`
	// SHA256 is the SHA-256 fingerprint of the certificate (DER), as hex.
	SHA256 string `json:"sha256"`
}

// SCPeer is the peer of a BACnet/SC connection, as far as it is known.
type SCPeer struct {
	// VMAC and DeviceUUID are those of the Connect-Request or Connect-Accept.
	VMAC       string `json:"vmac,omitempty"`
	DeviceUUID string `json:"device_uuid,omitempty"`
	// RemoteAddress is the peer's network address. It is not authenticated.
	RemoteAddress string         `json:"remote_address,omitempty"`
	Certificate   *SCCertificate `json:"certificate,omitempty"`
	// Capabilities are present once the peer's Connect-Request or Connect-Accept was read.
	Capabilities *SCCapabilities `json:"capabilities,omitempty"`
}

// SCConnectResult is the output of `sc connect`: the hub connection of bacnetctl's node.
type SCConnectResult struct {
	// Hub is the URI of the hub function the node was admitted by.
	Hub string `json:"hub"`
	// VMAC is the node's own VMAC.
	VMAC string `json:"vmac"`
	// Status is "primary" or "failover": which hub function the node is connected to.
	Status string `json:"status"`
	// Peer is the hub function.
	Peer       *SCPeer `json:"peer"`
	DurationMS float64 `json:"duration_ms"`
}

func (r *SCConnectResult) pairs() []string {
	p := []string{"Hub", TerminalSafe(r.Hub), "Connection", r.Status, "Node VMAC", r.VMAC}
	if r.Peer != nil {
		p = append(p, peerPairs("Hub ", r.Peer)...)
	}
	return append(p, "Time", fmt.Sprintf("%.1f ms", r.DurationMS))
}

func peerPairs(prefix string, peer *SCPeer) []string {
	p := []string{
		prefix + "VMAC", peer.VMAC,
		prefix + "Device UUID", peer.DeviceUUID,
		prefix + "address", TerminalSafe(peer.RemoteAddress),
	}
	if peer.Capabilities != nil {
		p = append(p, prefix+"capabilities", peer.Capabilities.text())
	}
	if c := peer.Certificate; c != nil {
		p = append(p, "Certificate subject", TerminalSafe(c.Subject), "Certificate issuer", TerminalSafe(c.Issuer),
			"Certificate expires", c.NotAfter, "Certificate SHA-256", c.SHA256)
	}
	return p
}

// TableHeaders implements format.TableMarshaler.
func (r *SCConnectResult) TableHeaders() []string { return []string{"PROPERTY", "VALUE"} }

// TableRows implements format.TableMarshaler.
func (r *SCConnectResult) TableRows() [][]string {
	var rows [][]string
	p := r.pairs()
	for i := 0; i+1 < len(p); i += 2 {
		if p[i+1] != "" {
			rows = append(rows, []string{p[i], p[i+1]})
		}
	}
	return rows
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *SCConnectResult) MarshalTextOutput() (string, error) { return fields(r.pairs()...), nil }

// Events of `sc hub run`: listening, then one record for every fact of the hub function
// (go-bacnet's sc.FactKind names).
const (
	SCHubListening = "listening"
	SCHubAdmitted  = "admitted"
	SCHubRefused   = "refused"
	SCHubClosed    = "closed"
)

// SCHubRecord is one thing that happened while `sc hub run` served its hub function.
type SCHubRecord struct {
	// Timestamp is when bacnetctl printed the record, RFC 3339 with milliseconds, UTC.
	Timestamp string `json:"timestamp"`
	// Event is "listening", or the kind of a fact: "admitted", "refused", "closed",
	// "decided", "nak-sent", "nak-received", "malformed" or "limit".
	Event string `json:"event"`
	// Address is the TCP address the hub function accepts connections on (listening).
	Address string `json:"address,omitempty"`
	// VMAC and DeviceUUID are the hub function's own (listening).
	VMAC       string `json:"vmac,omitempty"`
	DeviceUUID string `json:"device_uuid,omitempty"`
	// Connection numbers the connections of the hub function, from 1 (facts).
	Connection uint64 `json:"connection,omitempty"`
	// Peer is the node of the connection, as far as it is known.
	Peer *SCPeer `json:"peer,omitempty"`
	// Error is why: the refusal, the close, the NAK, the malformed message or the limit.
	Error string `json:"error,omitempty"`
	// Gap is set when records before this one were lost because they came faster than
	// they were printed.
	Gap bool `json:"gap,omitempty"`
}

func (r *SCHubRecord) detail() string {
	var parts []string
	if r.Event == SCHubListening {
		parts = append(parts, "on "+r.Address, "vmac "+r.VMAC, "uuid "+r.DeviceUUID)
	} else {
		parts = append(parts, fmt.Sprintf("connection %d", r.Connection))
		if p := r.Peer; p != nil {
			if p.VMAC != "" {
				parts = append(parts, p.VMAC)
			}
			if p.RemoteAddress != "" {
				parts = append(parts, "from "+TerminalSafe(p.RemoteAddress))
			}
			if p.Certificate != nil {
				parts = append(parts, strconv.Quote(p.Certificate.Subject))
			}
			if p.Capabilities != nil && r.Event == SCHubAdmitted {
				parts = append(parts, p.Capabilities.text())
			}
		}
		if r.Error != "" {
			parts = append(parts, TerminalSafe(r.Error))
		}
	}
	if r.Gap {
		parts = append(parts, "(records were lost before this one)")
	}
	return strings.Join(parts, "  ")
}

// TableHeaders implements format.TableMarshaler.
func (r *SCHubRecord) TableHeaders() []string { return []string{"TIME", "EVENT", "DETAIL"} }

// TableRows implements format.TableMarshaler.
func (r *SCHubRecord) TableRows() [][]string {
	return [][]string{{clock(r.Timestamp), fmt.Sprintf("%-12s", r.Event), r.detail()}}
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *SCHubRecord) MarshalTextOutput() (string, error) {
	return strings.TrimRight(fmt.Sprintf("%s  %-12s  %s", clock(r.Timestamp), r.Event, r.detail()), " "), nil
}

// SCHubSummary is what `sc hub run` reports on stderr when it stops.
type SCHubSummary struct {
	Address  string
	Admitted int
	Records  int
	Dropped  int
	Duration float64
}

// String implements fmt.Stringer.
func (s SCHubSummary) String() string {
	out := fmt.Sprintf("hub function on %s: served for %s, %s admitted, %s", s.Address, seconds(s.Duration),
		plural(s.Admitted, "connection", "connections"), plural(s.Records, "record", "records"))
	if s.Dropped > 0 {
		out += fmt.Sprintf(" (%d not printed: they came faster than stdout took them)", s.Dropped)
	}
	return out
}
