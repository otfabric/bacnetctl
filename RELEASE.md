# bacnetctl Releases

## v0.17.0

**Date:** 2027-01-01
**Previous release:** v0.16.0

Reaches devices and recipients behind a BBMD. go-bacnet is v0.30.0 (was v0.29.0); go-bacnet/scws stays at v0.7.0. Commands, flags, exit codes and JSON fields are unchanged.

### Fixed

- **`discover --names` reads devices behind a router beyond a BBMD.** The reads went to the BBMD that had forwarded the I-Am, which does not pass them on, and timed out. They now go to the router.
- **`router list` shows the router, not the BBMD**, for a router whose answer a BBMD forwarded, as with `--bbmd`.
- **`server run` sends event notifications to recipients behind a BBMD**, and its I-Am and I-Have to other networks behind one. Both went to the BBMD and were lost.

### Before you update

- **Alarm delivery of `server run`.** A recipient that a client entered by its device identifier and whose I-Am a BBMD forwarded gets its notifications only once it has answered a ReadProperty of the served device. Notifications before that are not sent later, and a recipient that does not answer gets none: enter it by its address. Allow these requests in firewalls.
- **The address of a router beyond a BBMD is not authenticated.** `discover --names` reads from the router that the forwarded message names, and `router list` shows it, without checking it first. Whoever can send bacnetctl a datagram can name another node. Commands that write take the address from you (`--device`): do not copy one from a discovery result on a network you do not trust ([SECURITY.md](SECURITY.md)).
- **NAT.** With `--names`, a router that is the BBMD itself is no longer reached when it names an address that you cannot reach and its datagrams come from an address of the same kind, as with NAT between two private networks. Give its reachable address with `--device`, `--network` and `--mac` to the other commands.
- **The risk of a broadcast loop through a BBMD remains** for `server run --bbmd`: see [SECURITY.md](SECURITY.md#serving-a-simulated-device). go-bacnet v0.30.0 has an optional check that reports suspected loops. bacnetctl does not turn it on.

### Documentation

- `bbmd bdt`, the README and SECURITY.md say that the table of a BBMD is read only here: its write is a legacy operation that a BBMD of ANSI/ASHRAE 135-2024 refuses (J.4.4.2), as `server run --bbmd` does with or without `--read-only`.

Not tested with a physical device or across a real BBMD.

---

## v0.16.0

**Date:** 2027-01-01
**Previous release:** v0.15.1

`sc hub run` can limit how many nodes are connected with the same certificate. go-bacnet is v0.29.0 (was v0.28.0); go-bacnet/scws stays at v0.7.0. **Updating alone does not protect a hub**: the limit is off until you set it, and without it nothing changes.

### Added

- `sc hub run --max-connections-per-certificate N` (`BACNETCTL_SC_MAX_CONNECTIONS_PER_CERTIFICATE`), 1 to 511, admits at most N nodes at once with the same operational certificate. The default, 0, sets no limit, as before: one certificate can then hold all 1024 places of the hub, and other nodes cannot connect. Set it to the largest number of nodes that share a certificate, 1 where none do; with a smaller number the nodes over it are refused. Up to 2N connections can be open with a certificate for a while ([README](README.md#bacnetsc), [SECURITY.md](SECURITY.md#bacnetsc)).
- A node over the limit gives a record with `event` `"limit"` and the new `error` `"sc: too many connections with this certificate"`. To bacnetctl as the node it is `sc_connect_failed`, exit code 4. No exit code and no JSON field is new.

---

## v0.15.1

**Date:** 2027-01-01
**Previous release:** v0.15.0

Moves to go-bacnet/scws v0.7.0 (was v0.6.0); go-bacnet stays at v0.28.0. The code of scws is unchanged: it now requires go-bacnet v0.28.0, which bacnetctl v0.15.0 already had. Commands, flags, exit codes and JSON output are unchanged.

### Documentation

- The date of v0.15.0 is that of its publication, 2027-01-01.

---

## v0.15.0

**Date:** 2027-01-01
**Previous release:** v0.14.5

`server run --read-only` refuses every request that changes the device, and text of a peer is escaped on stderr. go-bacnet is v0.28.0, with its security corrections; go-bacnet/scws stays at v0.6.0. Commands and flags are unchanged; one exit code changes (below); the JSON records of `server run --read-only` have new events and statuses.

### Breaking

- **`server run --read-only` refuses more.** Before, it refused writes and deletions only. It now also refuses CreateObject (dynamic-creation-not-supported, or unsupported-object-type for a type the device has no object of), AcknowledgeAlarm, DeviceCommunicationControl and ReinitializeDevice (service-request-denied), and with `--bbmd` Delete-Foreign-Device-Table-Entry (a BVLC-Result NAK). A time synchronization is printed as refused; the device's clock never followed one. COV subscriptions and foreign device registrations stay possible. Who notices: clients that create objects, acknowledge alarms, manage the device or delete foreign devices on a server that runs with `--read-only`. Without `--read-only` nothing changes.
- **A device's Abort of a request that changes it is an unknown outcome**: code `outcome_unknown` and exit code 5, with the abort reason under `bacnet`. Before, it was `abort_…` and exit code 6, as if the device had refused. A device can abort after it carried the request out. The Abort of a read is unchanged. Who notices: a script that tests for exit code 6 or `abort_…` after a write.
- **AtomicWriteFile with `--read-only` is refused with object/file-access-denied** (was property/write-access-denied), as a read-only File object refuses it. Who notices: a client or test that checks the error code.
- **Protocol_Object_Types_Supported with `--read-only`** no longer lists a type that is only creatable, because nothing can be created. Who notices: clients that read it from a device file with a creatable type of which it has no object.

### Added

- Records of `server run --read-only`: the events `acknowledge`, `comm-control`, `fd-delete` and `bdt-write`, always `refused`, and `status` `"refused"` on `create` and `time-sync` ([docs/json-output.md](docs/json-output.md)). Who notices: a script that accepts only the events it knows.

### Fixed

- "Outcome unknown" says that the answer cannot be used when the device answered a write with something other than its acknowledgement; it said that no acknowledgement arrived in time.
- Text that a BACnet/SC peer sent is written to stderr with its control characters escaped: in the `error:` line, the `cause:` lines and the `--debug` lines. JSON keeps the text as it is.
- An error whose message has several lines (the suggestions for an unknown command, several malformed environment variables) is one line on stderr. The `message` in JSON is unchanged. Who notices: a script that reads those lines from stderr.
- The Release workflow no longer offers `none`, which built the commit of the run and published it under the latest existing tag.

### Documentation

- SECURITY.md: what `--read-only` leaves open, and when to give `--no-foreign-devices`.

### Tests

- Every operation that `--read-only` refuses is sent to a served device, which must answer with the error, print the record and stay as it was.

---
## v0.14.5

**Date:** 2026-12-23
**Previous release:** v0.14.4

Moves to go-bacnet v0.27.0 (was v0.26.0); go-bacnet/scws stays at v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Changed

- go-bacnet v0.27.0, for `server run` with a BBMD: the device's own broadcasts are sent on the local network before they are forwarded to the peers and foreign devices, and one call into the BBMD takes at most the APDU timeout and 100 ms. bacnetctl uses the library's BBMD, which does not wait for anything but the network.

---
## v0.14.4

**Date:** 2026-12-23
**Previous release:** v0.14.3

Moves to go-bacnet v0.26.0 (was v0.25.0); go-bacnet/scws stays at v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Changed

- go-bacnet v0.26.0:
  - BACnet/SC: closing a node whose hub does not answer takes at most 5 s (was up to 15 s).
  - `sc connect` and `sc hub`: when records come faster than they are written, repeated facts (malformed frames, limits, NAKs) no longer take the places of the records about connections and decisions.
  - `server run`: bacnetctl's objects have no functions of their own and it sets no observer in the server, so the new bounds on application objects do not reach it.
- The repository follows otfabric/engineering policy 1.11 (was 1.9).

---
## v0.14.3

**Date:** 2026-12-05
**Previous release:** v0.14.2

Moves to go-bacnet v0.25.0 (was v0.24.0); go-bacnet/scws stays at v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Changed

- go-bacnet v0.25.0:
  - `sc connect` and the other BACnet/SC commands: the node opens and verifies its hub connection within `--sc-connect-wait` plus 100 ms. A Dialer or Conn method that has not returned by then refuses the connection. bacnetctl's Dialer is `scws.Dialer`, which watches its context, so its connections are made as before.
  - `sc hub`: connections over the hub's connection limit are aborted by a closer of their own rather than by the accept loop. When 64 of them already wait to be aborted, the next is left open and its `limit` record has no remote address.
  - `server run`: a source's share of the request workers is capped at all workers but one. bacnetctl sets no share, so its default share (one of the 4 workers) does not change.
  - bacnetctl sets no client `Authorizer`, no `VerifyOptions.Revoked` and no hub `Admit`, and calls no `Close` from a callback, so the other changes of v0.25.0 do not apply to it.

### Tests

- The existing suite runs against go-bacnet v0.25.0. No test changed.

---

## v0.14.2

**Date:** 2026-12-05
**Previous release:** v0.14.1

Moves to go-bacnet v0.24.0 (was v0.23.0); go-bacnet/scws stays at v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Security

- **go-bacnet v0.24.0 fixes [GHSA-7qfr-8qf6-7c7v](https://github.com/otfabric/go-bacnet/security/advisories/GHSA-7qfr-8qf6-7c7v)** (go-bacnet 0.6.0 to 0.23.0). bacnetctl v0.4.0 to v0.14.1 embed an affected go-bacnet. In `server run`, one peer whose requests met a slow hook or `Authorizer` could hold every request worker, and other peers' confirmed requests were dropped. bacnetctl's own hooks only queue a record and it sets no `Authorizer`, so its configuration does not meet the condition; the fix applies regardless.
- **go-bacnet v0.24.0 fixes [GHSA-44xh-mwgx-wh5p](https://github.com/otfabric/go-bacnet/security/advisories/GHSA-44xh-mwgx-wh5p)** (go-bacnet 0.21.1 to 0.23.0). bacnetctl v0.14.0 and v0.14.1 embed an affected go-bacnet. In `server run` with a BBMD, one source whose BBMD, network layer or route decisions were slow delayed every other source's link-layer work by its whole share. bacnetctl sets no `Authorizer` or route decision, and its BBMD is go-bacnet's own; the fix applies regardless.

### Changed

- go-bacnet v0.24.0. In `server run`:
  - The requests of one source (one IPv4 address, or one IPv6 /64) run on one of the 4 request workers at a time; its other requests wait, while the other workers serve other sources.
  - The sources are served in turn, by the workers and by the BBMD's link-layer work.
  - A hook is waited for until the request's deadline at most. bacnetctl's hooks return at once, so its answers do not change.

### Tests

- The existing suite runs against go-bacnet v0.24.0. No test changed.

---

## v0.14.1

**Date:** 2026-12-05
**Previous release:** v0.14.0

Moves to go-bacnet v0.23.0 (was v0.22.0); go-bacnet/scws stays at v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Changed

- go-bacnet v0.23.0, which fixes [GHSA-p575-642r-43pv](https://github.com/otfabric/go-bacnet/security-advisories/GHSA-p575-642r-43pv) and [GHSA-xj4m-vqcp-xvc8](https://github.com/otfabric/go-bacnet/security-advisories/GHSA-xj4m-vqcp-xvc8) (`server run`) and [GHSA-m2rx-3gjv-4fq3](https://github.com/otfabric/go-bacnet/security-advisories/GHSA-m2rx-3gjv-4fq3) (the BACnet/SC commands and `sc hub run`). The library runs the application's observers, diagnostic functions and log handlers off the goroutines that read from the network or keep time, and bounds `Poll`, `EvaluateEvents` and the hub's `Admit`. bacnetctl's callbacks only queue records, so their output is unchanged.
- **The BACnet/SC commands read the hub connection from the node.** go-bacnet v0.23.0 delivers a node's facts on a goroutine of its own, so the admission fact may arrive after `WaitConnected` returns. The commands now read the connection with `Node.Connection` instead of the fact their observer recorded.
- **stderr is written one line at a time.** The library's debug log and BACnet/SC facts are now written from the library's own goroutines while the command writes its lines; one lock keeps each write whole.

### Tests

- `internal/bac/sc_test.go`: `TestSCConnectWithASlowDebugOutput`: with a debug output that holds the admission fact for 300 ms, `sc connect` still reports the hub and its peer once the node is connected.

---

## v0.14.0

**Date:** 2026-12-05
**Previous release:** v0.13.0

Moves to go-bacnet v0.22.0 (was v0.20.0) and go-bacnet/scws v0.6.0 (was v0.3.0). This picks up the fixes of go-bacnet v0.21.0, v0.21.1 and v0.22.0 and the bounded openings of scws v0.5.0 and v0.6.0. Commands, flags, exit codes and JSON output are unchanged.

### Breaking

- **`sc hub run` limits connections in their opening.** With scws v0.5.0 and v0.6.0, the hub function's listener has at most 64 connections in their opening (TCP accept to completed WebSocket upgrade) at a time, and at most 8 of them from one source address. A connection beyond either limit is closed at once. The TLS handshake and the upgrade request of one connection together take at most the handshake timeout. Established connections are not affected. Who notices: more than 8 nodes behind one address that connect to `sc hub run` at the same moment. Those beyond the limit fail and reconnect.

### Changed

- go-bacnet v0.22.0. `server run`, the client commands, and the BACnet/SC node and hub stop waiting at shutdown for code that does not return. bacnetctl's own callbacks only queue records, so their output is unchanged. go-bacnet v0.21.0 and v0.21.1 run `server run`'s BBMD and link-layer decisions off the receive loop, and give one source at most 8 of the 64 places of that queue.
- go-bacnet/scws v0.6.0. See Breaking.

### Tests

- The existing suite runs against go-bacnet v0.22.0 and scws v0.6.0. No test changed.

---

## v0.13.0

**Date:** 2026-12-02
**Previous release:** v0.12.0

Moves to go-bacnet v0.20.0. BACnet/SC now verifies a peer's certificate as ANSI/ASHRAE 135-2024 AB.7.4 asks and sends the Hello header option, as AB.2.3.1.2 asks. Two new flags: `--sc-legacy-hello` for peers that predate the Hello option, and `--sc-strict-x509` to keep the old certificate checks. Without `--sc-hub` nothing changes.

### Breaking

- **The Hello header option is sent by default.** bacnetctl's node includes it in every Connect-Request, and `sc hub run` in every Connect-Accept, announcing no capability (AB.2.3.1.2). In v0.12.0 the node sent none, and the hub answered only a node's Hello. This affects a peer that predates protocol revision 29. To restore the v0.12.0 node behaviour, use `--sc-legacy-hello` (`BACNETCTL_SC_LEGACY_HELLO=true`), which omits the option:

  ```bash
  bacnetctl read --sc-hub wss://hub.example:4443/ --sc-legacy-hello --device vmac:024f738fb4b3 av:1 pv
  bacnetctl sc hub run --sc-legacy-hello --tls-cert hub.pem --tls-key hub.key --tls-ca ca.pem --sc-uuid $UUID
  ```

  A peer's Hello is still shown (`capabilities.hello`). Because a bacnetctl peer now sends Hello, `hello` is `true` for one.
- **Certificate verification follows 135-2024 AB.7.4.** A peer's certificate must be valid now and signed directly by an issuer certificate in `--tls-ca`. Nothing else of the issuer certificate is checked: its validity period, CA flag, key usage and name constraints no longer refuse a peer. To keep those checks, use `--sc-strict-x509` (`BACNETCTL_SC_STRICT_X509=true`), Go's chain validation as in v0.12.0.
- **MD5 and SHA-1 refused.** A peer certificate signed with MD5 or SHA-1 is refused in both modes, as RFC 8446 §4.4.2.4 has TLS 1.3 do: aborting is required for MD5 and recommended for SHA-1.
- **Every certificate of `--tls-ca` is parsed as an issuer certificate.** A file with a certificate that does not parse is now exit `3` (`invalid_config`), naming the file and the certificate; before, it was skipped. A file without a certificate is `invalid_config`, as before.

### Added

- `--sc-legacy-hello` (`BACNETCTL_SC_LEGACY_HELLO`) on every `--sc-hub` command, `server run --sc-hub`, `sc connect` and `sc hub run`: send no Hello header option, for a peer that predates protocol revision 29 (a deviation from AB.2.3.1.2). bacnetctl never falls back to it on its own.
- `--sc-strict-x509` (`BACNETCTL_SC_STRICT_X509`) on the same commands: go-bacnet's `sc.StrictX509Validation`, Go's X.509 chain validation against `--tls-ca` in addition to AB.7.4.

### Changed

- go-bacnet v0.20.0 (was v0.19.0). The node and the hub function use `sc.NodeConfig.Verify` and `sc.HubConfig.Verify` with the issuer certificates of `--tls-ca`. The `--tls-ca` file no longer becomes a `RootCAs` pool.

### Documentation

- README (BACnet/SC flags, Hello, environment variables), SECURITY.md (`--tls-ca`), docs/exitcodes.md (`sc_peer_certificate`, `invalid_config` for `--tls-ca`), docs/json-output.md (`capabilities.hello`), and the help text of the `sc` commands.

### Tests

- `TestLoadSCTLS`: a `--tls-ca` bundle of two CA certificates and a key, which is skipped; an empty file; a file with only a key; an unparsable certificate; `--sc-strict-x509`.
- `TestSCConnectAndHubRun`: Hello both ways by default.
- `TestSCLegacyHello`: legacy node with default hub, default node with legacy hub, and legacy with legacy.
- `TestSCStrictX509`: an expired issuer certificate is accepted by default and refused with `--sc-strict-x509`, by the node (`sc_peer_certificate`) and by the hub function (`sc_refused`).
- e2e `TestBACnetSCHelloAndCertificates`, the built binary on loopback:
  - default ↔ default;
  - `--sc-legacy-hello` on the node, then on the hub;
  - a node certificate of an unknown CA (`sc_refused`, exit 4);
  - a hub certificate not signed by `--tls-ca` (`sc_peer_certificate`, exit 4);
  - an empty `--tls-ca` (`invalid_config`, exit 3).

---

## v0.12.0

**Date:** 2026-12-01
**Previous release:** v0.11.1

Adds BACnet Secure Connect (BACnet/SC): every client command and `server run` can run as a node of a hub function, and the new `sc` commands make a Device UUID, describe a hub connection and run a hub function. Without `--sc-hub` nothing changes: the commands speak BACnet/IP as before, and the exit codes and the JSON output of v0.11.1 are unchanged.

### Added

- **BACnet/SC transport** on every command that talks to a network, and on `server run` (README, "BACnet/SC"): `--sc-hub wss://host:port/path` connects bacnetctl as a node to that hub function (go-bacnet's `sc.Node` with the WebSocket transport `go-bacnet/scws`), and the command runs over BACnet/SC instead of a UDP socket. `--sc-failover-hub` names the failover hub function, `--sc-connect-wait` bounds the wait for the hub connection (10000 ms by default; a command stops waiting once every hub function has failed). The credentials are `--tls-cert`, `--tls-key` and `--tls-ca` (PEM files; TLS 1.3, mutual authentication, a peer's certificate signed directly by a CA certificate, AB.7.4) and the required `--sc-uuid`, each with its environment variable (`BACNETCTL_SC_HUB`, `BACNETCTL_SC_FAILOVER_HUB`, `BACNETCTL_SC_CONNECT_WAIT`, `BACNETCTL_TLS_CERT`, `BACNETCTL_TLS_KEY`, `BACNETCTL_TLS_CA`, `BACNETCTL_SC_UUID`). The key file is read, never printed or logged. With `--sc-hub`, `--bbmd` and `--interface` (for `server run` also `--listen`, `--port` and `--bbmd`) are refused, `bbmd bdt` and `bbmd fdt` are refused, and `--local-port` is ignored.
- **VMAC addresses, `vmac:HEX`, in arguments and in results.** Over BACnet/SC a node is addressed by its VMAC, written `vmac:` and twelve hex digits: `--device vmac:024f738fb4b3`, `--target vmac:…`. The address fields of the results carry the same text over BACnet/SC: `target`, `address` (`discover`, `whohas`, the listening record of `server run`), `from` (`events`), `router` (`router list`) and the `target.address` of a `policy_denied` error (docs/json-output.md). A script that parses these fields as `host:port` must accept `vmac:…` when it uses `--sc-hub`. The listening record of `server run` adds `hub`, the URI of the hub function, over BACnet/SC.
- **`sc uuid`**: a new random Device UUID (version 4) for `--sc-uuid`.
- **`sc connect`**: connects to the hub function, prints what the connection says about it and disconnects: the hub URI, primary or failover, the node's VMAC, and the hub's VMAC, Device UUID, address, certificate (subject, issuer, expiry, SHA-256) and the capabilities of the Hello header option of its Connect-Accept (`hello`, `identity_relay`; Addendum 135-2020cp).
- **`sc hub run`**: runs go-bacnet's hub function (`sc.Hub`) on `--listen` (`BACNETCTL_SC_LISTEN`; loopback and a free port by default) until Ctrl-C, SIGTERM or `--duration`, admitting every node whose certificate `--tls-ca` signed. A stream of records (JSON Lines with `--format json`): the listening record (address, VMAC, Device UUID), then every connection admitted, refused or closed, every NAK, malformed message and limit, with the node's VMAC, Device UUID, address, certificate and Hello capabilities.
- **Three transport codes** (exit `4`, docs/exitcodes.md): `sc_connect_failed` (the hub cannot be reached, does not answer within the connect wait, or closes the connection without a reason), `sc_peer_certificate` (bacnetctl refused the hub's certificate, or the connection was not TLS 1.3), `sc_refused` (the hub refused bacnetctl's certificate in the TLS handshake, or its Connect-Request with a BVLC-Result NAK).

### Changed

- Built on go-bacnet v0.19.0 (was v0.17.0) and go-bacnet/scws v0.3.0 (new dependency, with github.com/coder/websocket v1.8.15) (go-bacnet RELEASE.md, v0.18.0 and v0.19.0; scws/RELEASE.md, v0.3.0). The BACnet/IP client and server behave as before. In v0.19.0 the hub function answers with a Hello header option only a node whose Connect-Request carried one, which `sc hub run` inherits.

### Limitations

- bacnetctl's node sends no Hello header option. go-bacnet v0.19.0 has it as an option of the node (`sc.NodeConfig.SendHello`, off by default); bacnetctl does not expose it as a flag yet, so `sc connect` against a hub function of go-bacnet v0.19.0 shows `hello: false`.
- Direct connections between BACnet/SC nodes are not supported: everything goes through the hub function.
- BACnet/SC has been run only between go-bacnet's own node and hub function, on loopback; not against another BACnet/SC implementation or a physical device.

### Tests

- Unit tests (`internal/bac`, `cmd`, `internal/types`) with a CA and operational certificates made per test (`internal/sctest`): VMAC and Device UUID parsing, the flag checks, credential loading, the three transport codes (an untrusted hub, a node the hub refuses, nothing listening, a hub that says nothing, no hub at all), failover, `sc connect` against `sc hub run`, and `server run`, `device`, `discover`, the allow-list and `events` over BACnet/SC.
- e2e (`make e2e`): the built binary as `sc hub run`, as `server run --sc-hub`, and as the client (`read`, `write`, `discover`, `sc connect`) on loopback.

---

## v0.11.1

**Date:** 2026-12-01
**Previous release:** v0.11.0

No command or flag is added or changed; every command behaves as in v0.11.0, and the exit codes and the JSON output are unchanged.

### Changed

- Built on go-bacnet v0.17.0 (was v0.15.0) (go-bacnet RELEASE.md, v0.16.0 and v0.17.0). Both releases only add API, and the BACnet/IP client and server that bacnetctl uses behave as before. What they add, bacnetctl does not expose yet:
  - **BACnet/SC node** (v0.16.0, package `sc`): a BACnet/SC datalink with its hub connector, usable as the transport of the client and the server. Its WebSocket transport is the separate module `go-bacnet/scws`, which bacnetctl does not depend on. bacnetctl still speaks BACnet/IP only.
  - **BACnet/SC hub function** (v0.17.0, `sc.NewHub`), with an admission decision for each connecting node.
  - The one fix in these releases (v0.16.0, the internal BVLC-SC codec now encodes and parses a NAK for an unknown BVLC function) is in BACnet/SC code that bacnetctl does not use.

---

## v0.11.0

**Date:** 2026-12-01
**Previous release:** v0.10.2

Adds an allow-list of the services bacnetctl may send, with go-bacnet's own allow-lists, and exit code `12` for a request it refuses. Without the new flags nothing changes: there is no allow-list, the commands send what they sent before, and the exit codes and the JSON output of v0.10.2 are unchanged.

### Added

- **Allow-list** on every command that talks to a network (README, "Allow-list"): `--allow-confirmed-service` and `--allow-unconfirmed-service` (repeatable, or comma-separated; the name of the service in BACnetServicesSupported, such as `read-property` or `who-is`, or its service choice) pass go-bacnet's `client.WithAllowedConfirmedServices` and `client.WithAllowedUnconfirmedServices`. As in go-bacnet each kind stands on its own: a kind without a list is not restricted. `--allow-no-confirmed-services` and `--allow-no-unconfirmed-services` give the empty list, which allows nothing of that kind; no other spelling does (an empty value, or an empty list in the file, is refused). `--allow-list-file FILE` reads the same list from a JSON file (`confirmed_services`, `unconfirmed_services`, `no_confirmed_services`, `no_unconfirmed_services`). The operation classes go-bacnet already had still apply: `reinitialize` and `comm-control` still need `--yes-i-am-sure`. `server run` is not a client and has none of these flags.
- **Exit code `12`**, kind and code `policy_denied`: the allow-list refused a service and nothing was sent. The JSON error object adds `reason` (`"policy_denied"`), `operation` (the name of the service), `service` (`choice`, `confirmed`) and `target` (`address`, and `network`, `mac`, `broadcast`) (docs/exitcodes.md, docs/json-output.md). A command with a result of several parts reports a refused part in that part and exits `7` (`discover --names`). A malformed or contradictory allow-list exits `3` (`invalid_input`; `input_file_open_failed` and `invalid_config` for the file) before anything is sent.

### Changed

- Built on go-bacnet v0.15.0 (was v0.14.0) (go-bacnet RELEASE.md, v0.15.0): no public API change and no behaviour change; it adds an internal BVLC-SC codec that nothing uses.

---

## v0.10.2

**Date:** 2026-11-30
**Previous release:** v0.10.1

No command or flag is added or changed; the exit codes and the JSON output are unchanged.

### Changed

- Built on go-bacnet v0.14.0 (was v0.13.0) (go-bacnet RELEASE.md, v0.14.0). It adds two opt-in decision points (engineering policy 1.7) that bacnetctl does not set, so the client commands send and `server run` records what they did before:
  - **Client send allow-lists** (`client.WithAllowedConfirmedServices`, `client.WithAllowedUnconfirmedServices`, with the refusal reported as `client.FactSendRefused`): a per-service list of what a client may send. bacnetctl sets no list; each command sends only the services it is for.
  - **Route decision** (`server.WithRouteDecision`, `(*server.Server).ForgetRoute`): a decision before the server's router table records a router for a network. `server run` sets none, so it records every route it learns, as before.

---

## v0.10.1

**Date:** 2026-11-30
**Previous release:** v0.10.0

No command or flag is added or changed; the exit codes and the JSON output are unchanged.

### Changed

- Built on go-bacnet v0.13.0 (was v0.11.2) (go-bacnet RELEASE.md, v0.12.0 and v0.13.0). v0.12.0 only adds API that bacnetctl does not use. v0.13.0 (engineering policy 1.7) adds decision points and security facts that bacnetctl does not set, so `server run` and the client commands admit what they admitted before. For the tool this means:
  - **`server run`**: a hook or object of the simulated device that ends its goroutine no longer stops a request worker, the receive loop or housekeeping; the request it served is answered with Abort(other). The DeviceCommunicationControl and ReinitializeDevice password (`--password`, `--password-file`) is compared as a SHA-256 digest in constant time; which passwords match is unchanged. A ConfirmedPrivateTransfer whose hook fails is answered with a ConfirmedPrivateTransfer-Error; `server run` sets no PrivateTransfer hook, so its answers do not change.
  - **Client commands**: go-bacnet's client now runs handlers and its diagnostic function on a goroutine of their own, so one that panics or ends its goroutine no longer stops the receive loop or ends the process. bacnetctl registers no handler of its own (`monitor`, `alarms` and `events` receive notifications through go-bacnet's subscriptions), so what the commands print does not change.
- The Release workflow uses the shared `go-binary-release.yml@v3.9.0`, which refuses draft release notes.

---

## v0.10.0

**Date:** 2026-11-19
**Previous release:** v0.9.1

No command or flag is added or changed; the exit codes and the JSON output are unchanged. A minor release because what `--bbmd` sees changes.

### Changed

- Built on go-bacnet v0.11.2 (was v0.10.0) (go-bacnet RELEASE.md, v0.11.0 to v0.11.2). For the tool this means:
  - **`--bbmd`** (foreign device): the commands hear the network only through the BBMD. A foreign device neither sends nor processes a broadcast on its local subnet (ASHRAE 135 J.2.12, interpretation IC 135-2024-8), so `discover --bbmd` no longer lists a device that answers only on the local subnet. Run `discover` without `--bbmd` for the local subnet.
  - **`--bbmd`**: a registration the BBMD does not answer is retried after 2, 4, 8, 16, then every 30 s, not after a full TTL, so a lost first registration is usually recovered within the command's time budget. A renewal whose answer is lost no longer interrupts broadcasts while the registration is still valid.
  - The names of object types and properties that bacnetctl prints and parses come from its own tables, so they do not change.

---

## v0.9.1

**Date:** 2026-11-16
**Previous release:** v0.9.0

No command or flag is added or changed.

### Changed

- Built on go-bacnet v0.10.0 (was v0.9.1) (go-bacnet RELEASE.md, v0.10.0). Its `### Breaking` entries concern `service.DecodeAuthRequest`, the form of context-tagged items in a decoded ReadRange acknowledgement, and the character set kept when a decoded text field is encoded again. bacnetctl reads trend and event logs through the library's typed log records, decodes no AuthRequest and encodes no decoded text field again, so its output does not change.

---

## v0.9.0

**Date:** 2026-11-15
**Previous release:** v0.8.1

Requires **Go 1.26+**. Built on go-bacnet v0.9.1. The exit codes and the JSON output are unchanged.

### Added

- **`--password-file FILE`** for `reinitialize`, `comm-control` and `server run`, and the variables **`BACNETCTL_PASSWORD_FILE`** and **`BACNETCTL_SERVER_PASSWORD_FILE`**: the password is read from a file (`-` = stdin), without the one line break at its end. A file of more than 4096 octets is refused. Giving both `--password` and `--password-file`, or setting both the password variable and the file variable, is refused (exit 3), so that neither is ignored without a word.
- CI runs every test as linux/386, where `int` has 32 bits as on the linux/armv7 release, and runs `make e2e` against the built binary.

### Fixed

- **Enumerated values bacnetctl has no name for** (units, event states, system status, event and notify types) are written as their number by every command and on every platform.
- **`trend`**: the message of an event log record is converted from its character set (UCS-2, UCS-4, ISO 8859-1) to UTF-8, as `events` already did. It was shown as the raw octets.
- **`file get --max-size`** above 2147483647 works on 32-bit platforms: a file within the limit was refused there (exit 3). The limit is unchanged (16 MiB by default, up to 4294967295).
- **`discover`, `whohas` and `router list` with `--target`** list only the answers that come from the target's address (the device there, or the devices and networks behind it when it is a router). An answer from another device that arrived during `--wait`, such as a broadcast I-Am, was listed as well. A target that does not answer now gives the documented empty result (exit 0) even when other devices answered. A `--target` that is a broadcast address, which was never documented, now lists nothing: broadcast, or use `--bbmd`, to ask a subnet.

### Changed

- **`--password` is deprecated** for `reinitialize`, `comm-control` and `server run`: it still works, and says on stderr that the password is on the command line and which flag or variable to use instead. stdout, the JSON output and the exit code are unchanged. `BACNETCTL_PASSWORD` and `BACNETCTL_SERVER_PASSWORD` are not deprecated.
- **Text and table output write the control characters of a device's strings as escapes**: object names, descriptions, vendor and model names, character string values, event messages and decoded fields show `\x1b`, `\r`, `\n`, `\t`, `\u0080`-`\u009f`, the bidirectional controls `\u202a`-`\u202e` and `\u2066`-`\u2069`, and octets that are not UTF-8 as `\xNN`. A string with a line feed or a tab, which was printed as it was, is now one line with `\n` or `\t`. JSON output keeps the strings as the device sent them.
- README documents how numbers are read today (nothing changes in this release): a numeric flag reads `010` as octal and `0x10` as hex, while its environment variable reads `010` as ten and refuses `0x10`; `unsigned:` and `signed:` read like the flags, `enum:` like the variables. Write numbers in decimal without a leading zero.

---

## v0.8.1

**Date:** 2026-11-15
**Previous release:** v0.8.0

No command or flag is added or changed.

### Changed

- Built on go-bacnet v0.9.1 (was v0.9.0) (go-bacnet RELEASE.md, v0.9.1). For the tool this means:
  - An answer with a missing, repeated or contradicting field that could only be misread is refused with a malformed-message error; a file read no longer reports a truncated file as complete.
  - The `any-value` alternative of a Trend Log Multiple record is shown as the value it holds.
  - The simulated device keeps at most 1 MiB of record data in one File object, answers an acknowledgement that changes nothing without sending it on, and answers a request with an Abort when its own code does not return normally.

---

## v0.8.0

**Date:** 2026-11-14
**Previous release:** v0.7.0

Requires **Go 1.26+**. Built on go-bacnet v0.9.0.

### Summary

go-bacnet v0.9.0, which tightens what a peer can make the client and the server build, keep or send. The changes reach `read`, `objects`, `trend` and `serve`.

### Changed

- go-bacnet v0.9.0.
- **`read`**: a device whose ReadPropertyMultiple answer carries properties other than the requested ones, in another order, or more or fewer of them, now fails the read (`ErrProtocolViolation`) instead of showing what it sent. A read of `all`, `required` or `optional` is unchanged.
- **`objects`**: never lists more objects than its limit, also when the device answers element by element.
- **`trend`**: the record limit counts the records kept from each page, not the count the device reports.
- **`serve`**:
  - writes through AtomicWriteFile, and writes a Schedule makes to the objects it references, now appear as `write` records (and are refused with `--read-only`);
  - datagrams from a non-IPv4 node are discarded;
  - segmented requests and replies, and COV references, are bounded (go-bacnet defaults);
  - as BBMD, a Forwarded-NPDU is passed on only when it comes from a BDT peer.

---

## v0.7.0

**Date:** 2026-11-08
**Previous release:** v0.6.0

Requires **Go 1.26+**. Built on go-bacnet v0.8.0.

### Summary

go-bacnet v0.8.0, tested against three more independent stacks (ulbios/bacnet, legacy BACpypes 0.19.0 and @bacnet-js/client 3.3.2, bacnet-interop v0.14.0). It fixes a client defect that reaches the commands.

### Fixed

- **A segmented answer from a device whose segments are longer than the Max APDU bacnetctl advertises** was dropped and the command timed out (exit 4). Legacy BACpypes sends segments of 1481 octets to a client that accepts 1476. bacnetctl still advertises at most 1476 and now receives them.

### Changed

- go-bacnet v0.8.0.

---

## v0.6.0

**Date:** 2026-11-08
**Previous release:** v0.5.0

Requires **Go 1.26+**. Built on go-bacnet v0.7.0.

### Summary

`trend` reads trend log multiple and event log objects too: go-bacnet v0.7.0 decodes their Log_Buffer records, which it refused before (found in recorded traffic of a PolarSoft and an Automated Logic device).

### Added

- **`trend` on a trend log multiple:** each record holds one value per logged property (`kind` `"values"`, JSON `values`); a property the device could not read shows its error code. Status and time-change records as for a trend log.
- **`trend` on an event log:** each record holds the event notification (`kind` `"event"`, JSON `event`: `event_object`, `event_type`, `from_state`, `to_state`, `notification_class`, `priority`, `message`); the table shows `out-of-range of analog-input:1: normal -> low-limit`.

### Fixed

- **`server run` acknowledged ReinitializeDevice START_BACKUP, END_BACKUP, START_RESTORE, END_RESTORE and ABORT_RESTORE** although the simulated device has no backup or restore procedure. It now refuses them with services/service-request-denied, as go-bacnet v0.7.0's server does without a hook and as recorded devices without backup support do (a WattStopper LMBC-300, go-bacnet testdata/captures). The record says `status` `"refused"`. COLDSTART, WARMSTART and ACTIVATE_CHANGES are acknowledged and recorded (`"allowed"`) as before.

### Changed

- go-bacnet v0.7.0.
- `trend` on an object whose answer holds no log records says "is OBJECT a trend log, trend log multiple or event log?".

### Tests

- The simulated device has a trend log multiple and an event log (`bactest.Logs()`) with the record forms of the recorded devices; `TestTrend` reads both, as table, text and JSON, one request and `--all`.

---

## v0.5.0

**Date:** 2026-11-07
**Previous release:** v0.4.0

Requires **Go 1.26+**. Built on go-bacnet v0.6.0.

### Summary

`version` prints one line, the same in every OT Fabric CLI, and `version --json` one JSON object; shell completion now covers every flag and argument.

### Added

- **`version --json`:** one JSON line with the keys `name`, `version`, `tag`, `commit`, `built`, `libraries` (`name`, `version` of each OT Fabric library), `go`, `platform`, in that order and always present (docs/json-output.md). `--format json` and `BACNETCTL_FORMAT=json` print the same.
- **Shell completion** of every flag that takes a value: the fixed values as before, `.json` device files for `server run --config`, any file for `file put --input` and `file get --output`, and no file names for addresses, numbers and other free values; the arguments of commands that take none complete no file names either. bash, zsh, fish and PowerShell.

### Changed

- **`version` output:** one line, `bacnetctl 0.5.0 (tag v0.5.0, commit <full sha>, built <date>, go-bacnet 0.6.0, go1.26.x, linux/amd64)`; a build without a tag leaves out the tag part, and a build without injected metadata (`go build`, `go install`) reports the module version or `dev` and the VCS revision (with `-dirty`) the toolchain recorded. Was a multi-line `bacnetctl version: …` block. `--format table` prints the line too.
- **`version --format json`** keys (a JSON contract change): `name`, `version`, `tag`, `commit`, `built`, `libraries`, `go`, `platform`, `libraries` replace `version`, `tag`, `commit`, `build_date`, `go_version`, `os`, `arch`; the version has no leading `v`.
- **Makefile:** injects the version and tag only when HEAD is exactly on a tag (any other build reports `dev`), the version without the leading `v`, and the full commit SHA, as the release workflow does.

### Tests

- Version line and JSON with and without a tag, development fallback, key order, `--json`, `--format json|table|text` and `BACNETCTL_FORMAT=json`.
- `__complete` for the four shells and for flags of every kind; a walk of the command tree fails for a flag that takes a value without completion, and for one whose usage lists values that completes none.

---

## v0.4.0

**Date:** 2026-11-06
**Previous release:** v0.3.0

Requires **Go 1.26+**. Built on go-bacnet v0.6.0.

### Summary

New command group `server`: `server run` serves a simulated BACnet/IP device with go-bacnet's server, from a JSON device file or a built-in example, and prints what clients change as records; `server example` prints the example device file. One change in behaviour: property 133 is named `enable` (was `log-enable`).

### Added

- **`server run`:** serves one device on `--listen`/`--port` (default every address, UDP 47808; `--port 0` a free port) until Ctrl-C, SIGTERM or `--duration`, then exits `0`. The device comes from `--config` (a device file, a superset of the bacnet-interop device fixtures: `device-server-v1` and `device-baseline-v2` load as they are) or the built-in example; `--instance`, `--name` and `--vendor-id` override its identity. Analog, binary and multi-state inputs, outputs and values, characterstring, integer and positive-integer values, notification classes, trend logs and files; CreateObject for the types of `object_lifecycle.creatable_types`. Options: `--read-only`, `--password` (`BACNETCTL_SERVER_PASSWORD`, never printed), `--max-apdu`, `--max-segments`, and a BBMD on the same address (`--bbmd`, `--bdt`, `--bbmd-address`, `--no-foreign-devices`). Support and evidence are those of go-bacnet's docs/SERVER_SUPPORT.md; no interoperability is claimed beyond them.
- **`server run` records** on stdout (text, table or JSON Lines): `listening` (with the bound address), `write`, `create`, `delete`, `reinitialize`, `time-sync`; shapes in docs/json-output.md.
- **Exit codes** of `server run` in docs/exitcodes.md: `3` with `invalid_config` for a device file that cannot be served, `input_file_open_failed` for one that cannot be read, `invalid_input` for flags; `4` for a port in use. No new codes.
- **`server example`:** prints the built-in example device as a device file.
- New environment variables `BACNETCTL_SERVER_*` (see the README); `BACNETCTL_DURATION` and `BACNETCTL_INTERFACE` also apply to `server run`.

### Changed

- **Property 133** is named `enable`, as in ANSI/ASHRAE 135 and go-bacnet (was `log-enable`). This changes the `property` field of `read`, `describe` and `monitor` output for that property; `log-enable` is still accepted as input.
- Built on go-bacnet v0.6.0.

### Tests

- Device file parsing and validation, error paths included; the two bacnet-interop fixtures (copies in internal/bac/testdata, from bacnet-interop 4a5b44c).
- The server on 127.0.0.1 port 0, read and written by the go-bacnet client and by the bacnetctl commands: writes, create and delete, read-only, password, time synchronization, BBMD table, port in use, output failure, record queue overflow.
- e2e: the built binary serves, is read and written, and stops with exit `0` on SIGINT and SIGTERM; an invalid device file exits `3`.

---

## v0.3.0

**Date:** 2026-11-04
**Previous release:** v0.2.2

Requires **Go 1.26+**. Built on go-bacnet v0.5.0.

### Summary

SAST review (gosec and opengrep at low severity and confidence: 34 findings, 33 fixed and 1 false positive recorded) and hardening. Changes in behaviour: `file get` creates its output file with mode 0600; `time sync` and `ack` refuse a year a BACnet date cannot hold, and `file put` a write past the last addressable octet (exit 3, nothing sent); `device` leaves out a number wider than 32 bits; `decode` reports a property reference wider than 32 bits as malformed. Details under Changed.

### Changed

- **`file get`:** a new `--output` file is created with mode 0600 (was 0644): a file object can hold a device configuration or credentials. An existing file keeps its mode.
- **`time sync --time`** and **`ack --event-time`:** a year outside 1900-2154 is refused with exit code 3 (`invalid_input`); nothing is sent. Before, it wrapped and the device was sent another date (a year of 2300 went out as 2044). For `time sync` the UTC form is checked too.
- **`file put`:** `--start` plus the input length past octet 2^31-1, the last a file object can address, is refused with exit code 3 before anything is sent (was exit 6 from go-bacnet).
- **`device`:** a number the device sends wider than 32 bits (vendor identifier, max APDU, database revision and the other numeric fields) is left out of the result instead of shown as its low 32 bits.
- **`decode`:** a ReadPropertyMultiple request with a property identifier or array index wider than 32 bits is malformed.
- A UCS-4 character string with a code point above U+10FFFF shows U+FFFD instead of a wrapped value.
- Built on go-bacnet v0.5.0, which refuses out-of-range values from devices in the same way (see its release notes).
- Go 1.26 floor, CI on Go 1.26 and 1.27, shared workflows v3.3.1.

### Tests

- A hostile device in the command tests: numbers wider than 32 bits, invalid UCS-4 code points, an object type above 65535, silence, junk datagrams, and malformed or truncated answers.
- The e2e suite (`make e2e`) also builds the simulator `bacsim` and runs the binary against it: discover, read, device, file get, time sync and JSON output.
- Fuzz targets for the request decoder, whole-frame decoding and character-set text.
- Boundary tests for the range checks, the date-year limit and the test device's weekday (wrong before the 10th of the month).

---

## v0.2.2

**Date:** 2026-10-31
**Previous release:** v0.2.1

### Changed

- Policy 1.2: build output in `bin/` and `release/`, a per-package coverage floor, and more tests and CI. No change in behaviour.
- Built on go-bacnet v0.4.1.

---

## v0.2.1

**Date:** 2026-10-30  
**Previous release:** v0.2.0

### Summary

`monitor` no longer hides that notifications were lost.

### Fixes

- **`monitor`:** when notifications were lost because output could not keep up, and a subscription renewal came before the next notification, that notification was printed without the `gap` field (text: "notifications were lost before this one"). It now carries the mark.

### Documentation

- `docs/json-output.md`: `timestamp` is when a record is printed, not when it arrived, and the order of records holds per object only. The output itself did not change.

---

## v0.2.0

**Date:** 2026-10-30
**Previous release:** v0.1.0

### Summary

**Breaking for scripts:** the exit codes follow the OT Fabric organisation table (ADR-0006 of otfabric/engineering). Nothing else changes in the commands.

### Exit codes

| Case | Old | New | JSON error |
|---|---|---|---|
| `context_canceled` (interrupted before a result) | 10 | 130 | kind `interrupted`, was `internal` |
| `unsupported` | 6 | 8 | kind `unsupported`, was `protocol` |

Every other exit code is unchanged. See [docs/exitcodes.md](docs/exitcodes.md).

### Environment

`BACNETCTL_FORMAT` is now the canonical name of the format variable; `BACNETCTL_OUTPUT_FORMAT` stays accepted, and `BACNETCTL_FORMAT` wins when both are set.

---

## v0.1.0

**Date:** 2026-10-30  
**Previous release:** none

### Summary

First release. bacnetctl is a command-line client for **BACnet/IP**: it finds devices, reads and writes their properties, lists their objects, watches values change, reads alarms, trend logs and files, shows routers and BBMD tables, and decodes captured frames. Built on [go-bacnet](https://github.com/otfabric/go-bacnet) v0.4.0.

### Highlights

- **`discover`:** Who-Is / I-Am by broadcast, to one address (**`--target`**), through a BBMD as a foreign device (**`--bbmd`**) or to one BACnet network behind a router (**`--network`**); **`--low`** / **`--high`** for a range of device instances, **`--names`** for the names of the devices.
- **`whohas`:** Who-Has / I-Have by object name (**`--name`**) or identifier (**`--object`**).
- **`read`:** One property with ReadProperty, several properties of several objects with ReadPropertyMultiple, split to the device's APDU size. Objects and properties by name, short form or number; array indexes; the special properties **`all`**, **`required`** and **`optional`**. A property the device refuses is reported in its row and the others are still read (exit code **7**). Devices without ReadPropertyMultiple are read one property at a time.
- **`objects`:** The object list with names and, with **`--values`**, present values with units, status flags and descriptions; **`--type`**, **`--limit`**.
- **`describe`** and **`device`:** Every property of one object, decoded; identity and capabilities of a device, with the services and object types it supports by name.
- **`write`** with several properties: one WritePropertyMultiple request for any number of `OBJECT PROPERTY VALUE` groups. The device stops at the first write it refuses; the result reports every write as written, failed (with the error of the device) or not-written, with exit code **7**.
- **`create`** and **`delete`:** CreateObject with an instance of your choice or the device's and typed initial values (**`--name`**, `PROPERTY=VALUE`); DeleteObject, only with an explicit **`--yes-i-am-sure`**. Both are sent exactly once.
- **`write`** and **`release`:** WriteProperty with typed values (**`real:`**, **`unsigned:`**, **`signed:`**, **`bool:`**, **`enum:`**, **`string:`**, **`double:`**, **`octets:`**, **`bits:`**, **`date:`**, **`time:`**, **`object:`**, **`null`**), or the type looked up from the device; **`--priority`**, **`--index`**. Everything is validated before anything is sent, and a write is sent exactly once. A write that is not acknowledged is reported as **outcome unknown** (exit code **5**, code `outcome_unknown`), never as success or failure.
- **`monitor`:** SubscribeCOV, or SubscribeCOVProperty with **`--property`** and **`--increment`**; **`--confirmed`**, **`--lifetime`**, **`--count`**, **`--duration`**. Subscriptions are renewed while monitoring runs and cancelled on the device when it ends. **`--poll`** reads at an interval instead, for devices without COV.
- **`alarms`**, **`ack`**, **`events`:** GetEventInformation with GetAlarmSummary as fallback; AcknowledgeAlarm with the state and time stamp read from the object; a listener for event notifications.
- **`trend`:** Trend log records with ReadRange by position: **`--start`**, **`--count`**, **`--all`**.
- **`file get`** and **`file put`:** AtomicReadFile and AtomicWriteFile for stream-access files, with the SHA-256 of the content.
- **`time sync`:** TimeSynchronization or UTCTimeSynchronization (**`--utc`**), to one device or by broadcast.
- **`router list`**, **`bbmd bdt`**, **`bbmd fdt`:** Who-Is-Router-To-Network; the broadcast distribution table and the foreign device table of a BBMD. Devices behind a router are addressed with **`--network`** and **`--mac`** in every device command.
- **`reinitialize`** and **`comm-control`:** ReinitializeDevice and DeviceCommunicationControl, only with an explicit **`--yes-i-am-sure`**. The password (**`--password`** or `BACNETCTL_PASSWORD`) is never printed.
- **`decode`:** Offline decoding of a BACnet/IP datagram from hex: BVLC, NPDU, APDU and the service with its parameters.
- **`types`** and **`properties`:** The object types and property identifiers bacnetctl knows by name.
- **Addressing:** **`--device host[:port]`**; **`--local-port`** (a free port for work with one device, 47808 for the commands that need broadcasts), **`--interface`**, **`--bbmd`**, **`--timeout`**, **`--retries`**.
- **Output:** **`--format text|json|table`** on every command; streams write JSON Lines. Values with names for enumerations, units and bit strings; character strings in UTF-8, UCS-2, UCS-4 and ISO 8859-1. A single JSON error object on failure with `--format json`, carrying the error class and code of the device, also for an invocation that is refused before a command runs (an unknown flag, a missing argument); stable exit codes (0, 2, 3, 4, 5, 6, 7, 10). **`version --format json`** for scripts. The JSON shapes and exit codes are documented in **`docs/json-output.md`** and **`docs/exitcodes.md`**.
- **Environment:** Every configuration flag has a **`BACNETCTL_*`** variable; a flag wins over the environment.
- **`--debug`:** Logs the diagnostics of the BACnet client and shows the causes of an error.
- **Completion:** bash, zsh, fish and PowerShell; object types, property names and the values of flags.

### Limitations

- BACnet/IP over IPv4 only: no BACnet/SC, no BACnet/IPv6, no MS/TP data link (MS/TP devices are reached through a router).
- Client only: bacnetctl is not a BACnet device and does not answer Who-Is.
- No list element services (AddListElement, RemoveListElement), no text messages, no private transfer, and no SubscribeCOVPropertyMultiple: `monitor` subscribes per object.
- `write` with several properties is not turned into single writes for a device without WritePropertyMultiple.
- Files: stream access only. Trend logs: by position only, not by time or sequence number.
- `time sync` cannot address one device behind a router.
- The name tables cover the standard object types and the common standard properties; others are written by number. Vendor-proprietary enumerations are shown as numbers.
- Character strings in the DBCS and JIS X 0208 character sets are not converted.

### Quality

- **Tests:** Whole-module statement coverage of **93%**, with a floor of 85% enforced by **`make coverage`** (`COVERAGE_MIN`). Every command is tested through the real command tree against an in-process simulated BACnet/IP device (**`internal/bactest`**), in all three output formats, with its exit codes.
- **Interoperability:** Run by hand against bacnet-stack 1.6.1, BACpypes3 0.0.110, BACnet4J 6.1.1, Worldiety, System.IO.BACnet 4.0.0 and the bacnet-stack router (bacnet-interop v0.10.0): every command except `events`, which no stack in that set can drive (`create` and `delete` succeed on bacnet-stack only: the other four refuse or do not implement them); the README lists which command ran against which stack. Not run against physical devices.
- **Hardware-free:** The test suite needs no device and no network beyond the loopback interface.

---
