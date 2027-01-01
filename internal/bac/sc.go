// SPDX-License-Identifier: MIT

package bac

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/errs"
	"github.com/otfabric/bacnetctl/internal/types"
	"github.com/otfabric/go-bacnet/bip"
	"github.com/otfabric/go-bacnet/sc"
	"github.com/otfabric/go-bacnet/scws"
)

// DefaultSCConnectWait is how long a command waits for its hub connection when
// --sc-connect-wait is 0: the connect wait timeout of go-bacnet's node.
const DefaultSCConnectWait = sc.DefaultConnectWait

// vmacPrefix marks a BACnet/SC address on the command line and in results.
const vmacPrefix = "vmac:"

// SCOn reports whether cfg runs the command over BACnet/SC.
func SCOn(cfg *config.SCConfig) bool { return strings.TrimSpace(cfg.SCHub) != "" }

// VMACText is a VMAC as bacnetctl writes it: vmac: and twelve hex digits.
func VMACText(v sc.VMAC) string { return vmacPrefix + v.String() }

// ParseVMAC parses vmac:HEX, the address of a BACnet/SC node: twelve hex digits, not the
// broadcast VMAC and not a reserved one.
func ParseVMAC(raw string) (sc.VMAC, error) {
	s := strings.TrimSpace(raw)
	rest, ok := strings.CutPrefix(strings.ToLower(s), vmacPrefix)
	if !ok {
		return sc.VMAC{}, fmt.Errorf("invalid address %q: over BACnet/SC a node is vmac: and twelve hex digits, for example vmac:024f738fb4b3", raw)
	}
	b, err := hex.DecodeString(rest)
	var v sc.VMAC
	if err != nil || len(b) != len(v) {
		return sc.VMAC{}, fmt.Errorf("invalid address %q: a VMAC is twelve hex digits, for example vmac:024f738fb4b3", raw)
	}
	copy(v[:], b)
	if !v.Valid() {
		return sc.VMAC{}, fmt.Errorf("invalid address %q: the broadcast VMAC and the reserved VMACs do not address a node", raw)
	}
	return v, nil
}

// checkAddress checks an address of the command line: host[:port] over BACnet/IP,
// vmac:HEX over BACnet/SC.
func checkAddress(raw string, overSC bool) error {
	if overSC {
		_, err := ParseVMAC(raw)
		return err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), vmacPrefix) {
		return fmt.Errorf("invalid address %q: a VMAC addresses a BACnet/SC node; give --sc-hub to run the command over BACnet/SC", raw)
	}
	_, err := config.ParseHostPort(raw)
	return err
}

// resolveAddress turns an address of the command line into the endpoint the client sends
// to: a VMAC over BACnet/SC (sc.VMAC.Endpoint), a BACnet/IP endpoint otherwise.
func resolveAddress(ctx context.Context, raw string, overSC bool) (bip.Endpoint, error) {
	if !overSC {
		if err := checkAddress(raw, false); err != nil {
			return bip.Endpoint{}, errs.InvalidInput(errs.CodeInvalidAddress, err.Error(), err)
		}
		return ResolveEndpoint(ctx, raw)
	}
	v, err := ParseVMAC(raw)
	if err != nil {
		return bip.Endpoint{}, errs.InvalidInput(errs.CodeInvalidAddress, err.Error(), err)
	}
	return v.Endpoint(), nil
}

// ParseDeviceUUID parses a Device UUID: 32 hex digits, with or without the dashes of the
// 8-4-4-4-12 form. The all-zero UUID is refused.
func ParseDeviceUUID(raw string) (sc.DeviceUUID, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' {
		s = strings.ReplaceAll(s, "-", "")
	}
	var u sc.DeviceUUID
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(u) {
		return u, fmt.Errorf("invalid Device UUID %q: use 8-4-4-4-12 hex, for example 6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa (bacnetctl sc uuid makes one)", raw)
	}
	copy(u[:], b)
	if u.IsZero() {
		return u, fmt.Errorf("invalid Device UUID %q: the zero UUID identifies no device", raw)
	}
	return u, nil
}

// NewDeviceUUID returns a random (version 4) UUID read from r.
func NewDeviceUUID(r io.Reader) (sc.DeviceUUID, error) {
	var u sc.DeviceUUID
	if _, err := io.ReadFull(r, u[:]); err != nil {
		return u, err
	}
	u[6] = u[6]&0x0F | 0x40
	u[8] = u[8]&0x3F | 0x80
	return u, nil
}

// SCUUID makes a Device UUID for `sc uuid`.
func SCUUID() (*types.SCUUIDResult, error) {
	u, err := NewDeviceUUID(rand.Reader)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return &types.SCUUIDResult{UUID: u.String()}, nil
}

// checkHubURI checks the URI of a hub function.
func checkHubURI(flag, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "wss" || u.Host == "" || u.User != nil {
		return fmt.Errorf("%s %q: use a secure WebSocket URI, wss://host:port/path", flag, raw)
	}
	return nil
}

// checkCredentials checks that the credentials of a node or hub are all given.
func checkCredentials(c *config.SCCredentials) error {
	if strings.TrimSpace(c.TLSCert) == "" || strings.TrimSpace(c.TLSKey) == "" || strings.TrimSpace(c.TLSCA) == "" {
		return fmt.Errorf("BACnet/SC needs the operational certificate, its key and the CA certificates: --tls-cert, --tls-key and --tls-ca")
	}
	if strings.TrimSpace(c.SCUUID) == "" {
		return fmt.Errorf("BACnet/SC needs the Device UUID of bacnetctl's node: --sc-uuid (or BACNETCTL_SC_UUID); bacnetctl sc uuid makes one")
	}
	_, err := ParseDeviceUUID(c.SCUUID)
	return err
}

// CheckSCNode checks the BACnet/SC settings of a node: the hub URIs and the credentials.
// Without --sc-hub there is no node, and --sc-failover-hub alone is refused.
func CheckSCNode(c *config.SCConfig) error {
	if !SCOn(c) {
		if strings.TrimSpace(c.SCFailoverHub) != "" {
			return fmt.Errorf("--sc-failover-hub needs --sc-hub, the primary hub function")
		}
		return nil
	}
	if err := checkHubURI("--sc-hub", c.SCHub); err != nil {
		return err
	}
	if strings.TrimSpace(c.SCFailoverHub) != "" {
		if err := checkHubURI("--sc-failover-hub", c.SCFailoverHub); err != nil {
			return err
		}
	}
	return checkCredentials(&c.SCCredentials)
}

// checkSCSocket checks the BACnet/SC settings of a command's socket: over BACnet/SC the
// flags of the BACnet/IP socket have no meaning.
func checkSCSocket(cfg *config.SocketConfig) error {
	if err := CheckSCNode(&cfg.SCConfig); err != nil || !SCOn(&cfg.SCConfig) {
		return err
	}
	if cfg.BBMD != "" {
		return fmt.Errorf("--bbmd registers with a BACnet/IP BBMD: it cannot be used with --sc-hub")
	}
	if cfg.Interface != "" {
		return fmt.Errorf("--interface chooses a BACnet/IP broadcast address: it cannot be used with --sc-hub")
	}
	return nil
}

// readPEM reads a credential file; a file that cannot be read is input_file_open_failed.
// The error names the flag and the file, never its content.
func readPEM(flag, path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.InvalidInput(errs.CodeInputFileOpenFailed, fmt.Sprintf("%s: cannot read %s: %v", flag, path, unwrapPath(err)), err)
	}
	return b, nil
}

func unwrapPath(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	return err
}

// LoadSCTLS reads the credentials of c into the base configuration and the verification
// options that go-bacnet's sc.TLSConfigWith turns into a BACnet/SC configuration (TLS 1.3,
// mutual authentication, the peer's certificate verified as ANSI/ASHRAE 135-2024 AB.7.4
// asks): every certificate of --tls-ca is an issuer certificate.
func LoadSCTLS(c *config.SCCredentials) (*tls.Config, sc.VerifyOptions, error) {
	var none sc.VerifyOptions
	certPEM, err := readPEM("--tls-cert", c.TLSCert)
	if err != nil {
		return nil, none, err
	}
	keyPEM, err := readPEM("--tls-key", c.TLSKey)
	if err != nil {
		return nil, none, err
	}
	caPEM, err := readPEM("--tls-ca", c.TLSCA)
	if err != nil {
		return nil, none, err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		e := fmt.Errorf("--tls-cert and --tls-key: not a certificate and its private key: %w", err)
		return nil, none, errs.InvalidInput(errs.CodeInvalidConfig, e.Error(), e)
	}
	issuers, err := parseIssuers(c.TLSCA, caPEM)
	if err != nil {
		return nil, none, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
	}
	opts := sc.VerifyOptions{Issuers: issuers}
	if c.SCStrictX509 {
		opts.Mode = sc.StrictX509Validation
	}
	// With its certificate and issuer certificates and nothing else set, the base
	// configuration is one sc.TLSConfigWith accepts.
	return &tls.Config{Certificates: []tls.Certificate{cert}}, opts, nil
}

// parseIssuers parses every CERTIFICATE block of the --tls-ca file path: the issuer
// certificates. Other PEM blocks are skipped. A file without one, or a certificate that
// does not parse, is an error that names the file and the block.
func parseIssuers(path string, b []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for block, rest := pem.Decode(b); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("--tls-ca %s: certificate %d does not parse: %w", path, len(out)+1, err)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--tls-ca %s: no PEM certificate in it", path)
	}
	return out, nil
}

// scWatch keeps what a node's facts say about its hub connection: why the last attempt
// failed. The node delivers its facts on a goroutine of its own, so the hub connection
// itself is read from the node (Node.Connection) once WaitConnected returns. failed is
// closed once every hub function has refused the node or could not be reached: the node
// would only try again after its reconnect timeout, longer than a command waits.
type scWatch struct {
	mu      sync.Mutex
	refused error
	pending map[string]bool
	failed  chan struct{}
	logw    io.Writer
}

func newSCWatch(c *config.SCConfig, logw io.Writer) *scWatch {
	w := &scWatch{pending: map[string]bool{strings.TrimSpace(c.SCHub): true}, failed: make(chan struct{}), logw: logw}
	if f := strings.TrimSpace(c.SCFailoverHub); f != "" {
		w.pending[f] = true
	}
	return w
}

func (w *scWatch) observe(f sc.Fact) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch f.Kind {
	case sc.FactRefused:
		w.refused = f.Err
		// A duplicate VMAC is retried at once with a new one (AB.6.2.2).
		if nak, ok := errors.AsType[*sc.NAKError](f.Err); ok && nak.Code == sc.ErrorCodeNodeDuplicateVMAC {
			break
		}
		if w.pending[f.Conn.URI] {
			delete(w.pending, f.Conn.URI)
			if len(w.pending) == 0 {
				close(w.failed)
			}
		}
	default:
		// The other facts change nothing the command waits for; --debug shows them.
	}
	if w.logw != nil {
		why := ""
		if f.Err != nil {
			why = ": " + types.TerminalSafe(f.Err.Error())
		}
		_, _ = fmt.Fprintf(w.logw, "debug: BACnet/SC %s, connection %d to %s%s\n", f.Kind, f.Conn.ID, f.Conn.URI, why)
	}
}

func (w *scWatch) lastRefusal() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.refused
}

// SCConnectWait is the connect wait of a --sc-connect-wait value in milliseconds.
func SCConnectWait(ms uint32) time.Duration {
	if ms == 0 {
		return DefaultSCConnectWait
	}
	return time.Duration(ms) * time.Millisecond
}

// OpenNode starts bacnetctl's BACnet/SC node and waits until it is connected to the
// primary or the failover hub function. It returns the node and the hub connection it
// was admitted on. debugw, when not nil, receives the node's facts.
func OpenNode(ctx context.Context, c *config.SCConfig, debugw io.Writer) (*sc.Node, sc.ConnInfo, error) {
	if err := CheckSCNode(c); err != nil {
		return nil, sc.ConnInfo{}, errs.WrapValidation(err)
	}
	base, verify, err := LoadSCTLS(&c.SCCredentials)
	if err != nil {
		return nil, sc.ConnInfo{}, err
	}
	uuid, _ := ParseDeviceUUID(c.SCUUID)
	w := newSCWatch(c, debugw)
	wait := SCConnectWait(c.SCConnectWait)
	node, err := sc.NewNode(sc.NodeConfig{
		ConnectWait:    wait,
		DeviceUUID:     uuid,
		PrimaryHubURI:  strings.TrimSpace(c.SCHub),
		FailoverHubURI: strings.TrimSpace(c.SCFailoverHub),
		TLS:            base,
		Verify:         verify,
		LegacyHello:    c.SCLegacyHello,
		Dialer:         scws.Dialer{},
		Observer:       w.observe,
	})
	if err != nil {
		return nil, sc.ConnInfo{}, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	go func() {
		select {
		case <-w.failed:
			cancel()
		case <-wctx.Done():
		}
	}()
	// The node delivers FactAdmitted on a goroutine of its own, possibly after WaitConnected
	// returned: the hub connection is read from the node. One that ended meanwhile counts as
	// not connected.
	err = node.WaitConnected(wctx)
	hub, connected := node.Connection()
	if err != nil || !connected {
		_ = node.Close()
		if ctx.Err() != nil {
			return nil, sc.ConnInfo{}, WrapError(ctx.Err())
		}
		return nil, sc.ConnInfo{}, scConnectError(c.SCHub, wait, w.lastRefusal())
	}
	return node, hub, nil
}

// scConnectError classifies why no hub connection was established within wait.
func scConnectError(uri string, wait time.Duration, cause error) *errs.Error {
	if cause == nil {
		cause = errors.New("no answer")
	}
	if errors.Is(cause, sc.ErrPeerCertificate) || errors.Is(cause, sc.ErrTLSVersion) {
		return errs.New(errs.KindTransport, errs.CodeSCPeerCertificate,
			fmt.Sprintf("BACnet/SC: the certificate of the hub at %s was refused: %v", uri, cause), cause)
	}
	if nak, ok := errors.AsType[*sc.NAKError](cause); ok {
		return errs.New(errs.KindTransport, errs.CodeSCRefused,
			fmt.Sprintf("BACnet/SC: the hub at %s refused the connection: %v", uri, nak), cause)
	}
	if remoteAlert(cause) {
		return errs.New(errs.KindTransport, errs.CodeSCRefused,
			fmt.Sprintf("BACnet/SC: the hub at %s refused bacnetctl's certificate in the TLS handshake: %v", uri, cause), cause)
	}
	return errs.New(errs.KindTransport, errs.CodeSCConnectFailed,
		fmt.Sprintf("BACnet/SC: no connection to the hub at %s (connect wait %s): %v", uri, wait, cause), cause)
}

// remoteAlert reports a TLS alert the peer sent: it refused the handshake.
func remoteAlert(err error) bool {
	if _, ok := errors.AsType[tls.AlertError](err); ok {
		return true
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "remote error" {
		return true
	}
	return false
}

// SCPeer describes the peer of a BACnet/SC connection for a result. hello says whether
// the peer's Connect-Request or Connect-Accept was read, so that its capabilities are
// known.
func SCPeer(c sc.ConnInfo, hello bool) *types.SCPeer {
	p := &types.SCPeer{RemoteAddress: c.RemoteAddr}
	if c.PeerVMAC != (sc.VMAC{}) {
		p.VMAC = VMACText(c.PeerVMAC)
	}
	if !c.PeerUUID.IsZero() {
		p.DeviceUUID = c.PeerUUID.String()
	}
	if hello {
		p.Capabilities = &types.SCCapabilities{Hello: c.PeerCapabilities.Hello, IdentityRelay: c.PeerCapabilities.IdentityRelay}
	}
	if cert := c.PeerCertificate; cert != nil {
		sum := sha256.Sum256(cert.Raw)
		p.Certificate = &types.SCCertificate{
			Subject:  cert.Subject.String(),
			Issuer:   cert.Issuer.String(),
			NotAfter: cert.NotAfter.UTC().Format(time.RFC3339),
			SHA256:   hex.EncodeToString(sum[:]),
		}
	}
	return p
}

// SCConnect connects to the hub function of cfg, describes the connection and
// disconnects.
func SCConnect(ctx context.Context, cfg *config.SCConnectConfig, logw io.Writer) (*types.SCConnectResult, error) {
	if !SCOn(&cfg.SCConfig) {
		e := fmt.Errorf("no hub function given: set --sc-hub wss://host:port/path (or BACNETCTL_SC_HUB)")
		return nil, errs.WrapValidation(e)
	}
	var debugw io.Writer
	if cfg.Debug {
		debugw = logw
	}
	start := time.Now()
	node, hub, err := OpenNode(ctx, &cfg.SCConfig, debugw)
	if err != nil {
		return nil, err
	}
	res := &types.SCConnectResult{
		Hub:        hub.URI,
		VMAC:       VMACText(node.VMAC()),
		Status:     node.Status().String(),
		Peer:       SCPeer(hub, true),
		DurationMS: ms(time.Since(start)),
	}
	if err := node.Close(); err != nil && !errors.Is(err, sc.ErrClosed) {
		return nil, WrapError(err)
	}
	return res, nil
}

// CheckSCConnect validates the configuration of `sc connect`.
func CheckSCConnect(cfg *config.SCConnectConfig) error {
	if !SCOn(&cfg.SCConfig) {
		return fmt.Errorf("no hub function given: set --sc-hub wss://host:port/path (or BACNETCTL_SC_HUB)")
	}
	return CheckSCNode(&cfg.SCConfig)
}

// DefaultSCListen is the address `sc hub run` listens on without --listen: loopback, a
// free port. The listening record says which.
const DefaultSCListen = "127.0.0.1:0"

// MaxSCPerCertificate is the largest --max-connections-per-certificate. Twice the limit can
// be open with one certificate for a while (sc.HubConfig.MaxConnectionsPerCertificate); with
// a larger limit that is every place of the hub function, and the limit protects nobody.
const MaxSCPerCertificate = (sc.DefaultMaxConnections - 1) / 2

func hubListen(cfg *config.SCHubRunConfig) string {
	if s := strings.TrimSpace(cfg.Listen); s != "" {
		return s
	}
	return DefaultSCListen
}

// CheckSCHub validates the configuration of `sc hub run`.
func CheckSCHub(cfg *config.SCHubRunConfig) error {
	if _, port, err := net.SplitHostPort(hubListen(cfg)); err != nil || port == "" {
		return fmt.Errorf("--listen %q: use host:port, such as 127.0.0.1:4443, or :4443 for every address", cfg.Listen)
	}
	if n := cfg.MaxPerCertificate; n > MaxSCPerCertificate {
		return fmt.Errorf("--max-connections-per-certificate %d: use 1 to %d, or 0 for no limit: twice as many connections can be open with one certificate for a while, and the hub function has %d places",
			n, MaxSCPerCertificate, sc.DefaultMaxConnections)
	}
	return checkCredentials(&cfg.SCCredentials)
}

// hubQueue passes the facts of the hub function to the goroutine that prints them,
// without ever blocking the hub: a record that does not fit is dropped, and the next one
// carries the gap mark.
type hubQueue struct {
	ch      chan *types.SCHubRecord
	mu      sync.Mutex
	lost    bool
	dropped int
}

func (q *hubQueue) push(r *types.SCHubRecord) {
	q.mu.Lock()
	defer q.mu.Unlock()
	r.Gap = q.lost
	select {
	case q.ch <- r:
		q.lost = false
	default:
		q.lost = true
		q.dropped++
	}
}

// hubRecord is a fact of the hub function as a record.
func hubRecord(f sc.Fact) *types.SCHubRecord {
	// The capabilities are known once the Connect-Request was read.
	known := f.Kind == sc.FactAdmitted || f.Kind == sc.FactDecided || f.Kind == sc.FactClosed
	r := &types.SCHubRecord{Event: f.Kind.String(), Connection: f.Conn.ID, Peer: SCPeer(f.Conn, known)}
	if f.Err != nil {
		r.Error = f.Err.Error()
	}
	return r
}

// HubRun runs a BACnet/SC hub function until ctx ends or --duration has passed, and emits
// a record when it listens and for every fact it reports: connections admitted, refused
// and closed, NAKs, malformed messages and limits.
func HubRun(ctx context.Context, cfg *config.SCHubRunConfig, logw io.Writer, emit func(*types.SCHubRecord) error) (summary types.SCHubSummary, err error) {
	if err := CheckSCHub(cfg); err != nil {
		return summary, errs.WrapValidation(err)
	}
	base, verify, err := LoadSCTLS(&cfg.SCCredentials)
	if err != nil {
		return summary, err
	}
	uuid, _ := ParseDeviceUUID(cfg.SCUUID)
	q := &hubQueue{ch: make(chan *types.SCHubRecord, serverQueue)}
	listen := hubListen(cfg)
	hub, err := sc.NewHub(sc.HubConfig{
		DeviceUUID:  uuid,
		TLS:         base,
		Verify:      verify,
		LegacyHello: cfg.SCLegacyHello,
		Listener:    scws.Listener{Address: listen},
		Observer:    func(f sc.Fact) { q.push(hubRecord(f)) },

		MaxConnectionsPerCertificate: int(cfg.MaxPerCertificate),
	})
	if err != nil {
		return summary, listenError(listen, err)
	}
	defer func() { _ = hub.Close() }()
	summary.Address = hub.Addr()

	start := time.Now()
	defer func() { summary.Duration = ms(time.Since(start)) }()
	if logw != nil {
		_, _ = fmt.Fprintf(logw, "BACnet/SC hub function on %s, %s (Ctrl-C to stop)\n", summary.Address, VMACText(hub.VMAC()))
		if n := cfg.MaxPerCertificate; n > 0 {
			_, _ = fmt.Fprintf(logw, "At most %d connected with the same certificate\n", n)
		}
	}
	out := func(r *types.SCHubRecord) error {
		r.Timestamp = Now()
		if err := emit(r); err != nil {
			return errs.Output(errs.CodeOutputWriteFailed, err)
		}
		summary.Records++
		if r.Event == types.SCHubAdmitted {
			summary.Admitted++
		}
		return nil
	}
	if err := out(&types.SCHubRecord{Event: types.SCHubListening, Address: summary.Address, VMAC: VMACText(hub.VMAC()), DeviceUUID: uuid.String()}); err != nil {
		return summary, err
	}
	stop, cancel := stopTimer(cfg.Duration)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return summary, drainHub(hub, q, out, &summary)
		case <-stop:
			return summary, drainHub(hub, q, out, &summary)
		case r := <-q.ch:
			if err := out(r); err != nil {
				return summary, err
			}
		}
	}
}

// drainHub stops the hub function and prints the records that are still queued: the
// connections it closed among them.
func drainHub(hub *sc.Hub, q *hubQueue, out func(*types.SCHubRecord) error, summary *types.SCHubSummary) error {
	_ = hub.Close()
	defer func() {
		q.mu.Lock()
		summary.Dropped = q.dropped
		q.mu.Unlock()
	}()
	for {
		select {
		case r := <-q.ch:
			if err := out(r); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

// listenError is why the hub function could not listen on addr.
func listenError(addr string, err error) error {
	if isAddrInUse(err) {
		return errs.New(errs.KindTransport, errs.CodeTransportPortInUse,
			fmt.Sprintf("TCP address %s is in use: another program on this host holds it; choose another --listen", addr), err)
	}
	return errs.New(errs.KindTransport, errs.CodeTransportBindFailed, fmt.Sprintf("cannot listen on %s: %v", addr, err), err)
}
