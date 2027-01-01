# Process exit codes

`bacnetctl` uses stable exit codes for scripting. A fatal error is rendered once: as one `error:` line on stderr, or as a single JSON `error` object on stdout when `--format json` is active. JSON is active when the command line has `--format json` or `BACNETCTL_FORMAT` says so (the flag wins), and that is honoured for usage errors too: an unknown flag or command, a wrong number of arguments or a malformed environment variable is answered with the JSON object, although no command ran.

| Code | Meaning |
|------|---------|
| 0 | Success (`ExitOK`) |
| 2 | Usage (`KindUsage`): unknown command or flag, wrong number of arguments, a value a flag cannot hold, a device management command or a `delete` without `--yes-i-am-sure` |
| 3 | Invalid input (`KindInvalidInput`): an object, property, value, address, combination of flags or environment variable that does not make sense, a device file of `server run` that cannot be served, or an allow-list (`--allow-*`, `--allow-list-file`) that is malformed or contradicts itself. Nothing was sent (nothing was bound) |
| 4 | Transport (`KindTransport`): the local UDP port is in use or cannot be opened, a host name does not resolve, a datagram cannot be sent, a BBMD does not accept the foreign device registration; over BACnet/SC, no hub connection (`sc_connect_failed`, `sc_peer_certificate`, `sc_refused`), or the address of `sc hub run` is in use |
| 5 | Timeout (`KindTimeout`): the device did not answer in time. For a request that changes the device (a write, an acknowledgement, a restart) this means the **outcome is unknown**: code `outcome_unknown` |
| 6 | Device or protocol (`KindDevice`, `KindProtocol`): the device refused the request with an Error or a Reject, ended a read with an Abort, or what it sent violates the protocol |
| 7 | Partial success (`ExitPartial`): a **valid** result was written to stdout, and it holds failures: a property of `read` or `describe` the device refused, a write of a `write` with several properties the device refused (those before it are written, those after it are not), an object of `objects` whose name could not be read, a device of `discover --names` that did not give its names |
| 8 | Unsupported (`KindUnsupported`): the operation is not supported: code `unsupported` (an optional service the device does not provide, such as ReadPropertyMultiple for `required` and `optional`) |
| 10 | Output / internal (`KindOutput`, `KindInternal`): the result could not be written, or something unexpected happened |
| 12 | Policy denied (`KindPolicyDenied`): the allow-list refused a service the command was about to send: code `policy_denied`. Nothing was sent |
| 130 | Interrupted (`KindInterrupted`): Ctrl-C or SIGTERM before a one-shot command had its result |

**Kind vs code:** `kind` drives the exit code; `code` in the JSON error object is stable for machines. Do not parse the human `message`.

| `kind` | `code` values |
|--------|---------------|
| `usage` | `invalid_input`, `confirmation_required` |
| `invalid_input` | `invalid_input`, `invalid_format`, `invalid_address`, `invalid_config`, `input_file_open_failed`, `input_decode_failed` |
| `transport` | `transport_port_in_use`, `transport_bind_failed`, `transport_resolve_failed`, `transport_send_failed`, `foreign_device_registration_failed`, `connection_lost`, `sc_connect_failed`, `sc_peer_certificate`, `sc_refused` |
| `timeout` | `request_timeout` (no answer to a request), `outcome_unknown` (a request that changes the device was sent and not acknowledged, or the device ended it with an Abort) |
| `device_error` | for an **Error**: the BACnet error code with underscores, such as `unknown_object`, `unknown_property`, `write_access_denied`, `value_out_of_range`, `invalid_data_type`, `invalid_array_index`, `password_failure`; for a **Reject**: `reject_` and the reason, such as `reject_unrecognized_service`; for an **Abort**: `abort_` and the reason, such as `abort_segmentation_not_supported` |
| `protocol` | `protocol_violation`, `malformed_response`, `apdu_too_large`, `no_route`, `bvlc_result` (a BBMD refused a request) |
| `output` | `json_encode_failed`, `table_render_failed`, `output_write_failed`, `output_file_write_failed` |
| `unsupported` | `unsupported` |
| `internal` | `internal_unexpected` |
| `interrupted` | `context_canceled` |
| `policy_denied` | `policy_denied` |

The code of a `device_error` is not a closed list: it follows what the device answers. A code or reason go-bacnet has no name for is written `code_N` or `reason_N`. The error object carries the device's answer in full under `bacnet`: see [json-output.md](json-output.md).

**Outcome unknown:** BACnet/IP runs on UDP. When the acknowledgement of `write`, `release`, `create`, `delete`, `ack`, `file put`, `reinitialize` or `comm-control` does not arrive, the request may or may not have reached the device. bacnetctl never sends such a request a second time. It exits `5` with code `outcome_unknown`; read the state of the device before you repeat the command. An Abort of such a request is an unknown outcome too: a device can send one after it carried the request out, in full or in part. A read that is not answered is retransmitted (`--retries`) and ends with `request_timeout`.

**Several writes:** `write` with more than one property sends one WritePropertyMultiple. A device refuses it as a whole (`6`: it does not implement the service, or it does not say which write failed) or names the first write it refused: then the result is written with a status per write and the exit code is `7`.

**Partial exit:** only after a success payload was written. A failure to open the socket, to validate or to write is fatal and uses the codes above, never `7`. With **one** property, `read` uses ReadProperty and a refusal of the device is fatal (`6`); with several, the refusal is in the row of that property (`7`).

**Nothing found:** `discover`, `whohas` and `router list` exit `0` with an empty result when nothing answers. With `--target`, only the answers from that address count: when the target does not answer, the result is empty too, whatever other devices sent. A device that does not answer a request addressed to it is a timeout (`5`).

**Streaming commands:** `monitor` and `events` write one record at a time. Stopping them with Ctrl-C (SIGINT) or SIGTERM ends the stream normally and does not change the exit code: they exit `0` when they end by `--count`, `--duration` or a signal. A subscription the device refuses ends `monitor` before it starts, with the fatal code of that error.

**`server run`:** serves until it is stopped. Ctrl-C (SIGINT), SIGTERM or the end of `--duration` stops it normally: exit `0`. An unreadable device file is `3` with `input_file_open_failed`; a device file that is not JSON, has an unknown field, a field that does not apply to its object type, an object type bacnetctl cannot serve or a value out of range, is `3` with `invalid_config`; a flag that does not make sense (`--listen` not IPv4, `--bdt` without `--bbmd`, a password longer than 20 octets) is `3` with `invalid_input`. Nothing is bound then. A port another program holds is `4` (`transport_port_in_use`). stdout that cannot be written while serving is `10` (`output_write_failed`).

**Commands that change a device:** `write`, `release`, `create`, `delete`, `ack`, `time sync`, `file put`, `reinitialize` and `comm-control` validate everything before sending; a rejected invocation exits `2` or `3` and has sent nothing. The password of `reinitialize` and `comm-control` (and of `server run`) is part of that: a password file that cannot be read is `3` with `input_file_open_failed`; a file of more than 4096 octets, a password longer than 20 octets, or both `--password` and `--password-file` (or both of their variables) is `3` with `invalid_input`. Without `--yes-i-am-sure` the exit code is `2` and no password is read. A refusal by the device exits `6`, a missing answer `5` (outcome unknown). `time sync` is an unconfirmed service: it exits `0` once the request is sent.

**Allow-list:** `--allow-confirmed-service`, `--allow-unconfirmed-service`, `--allow-no-confirmed-services`, `--allow-no-unconfirmed-services` and `--allow-list-file` restrict the services a command may send (go-bacnet's `client.WithAllowedConfirmedServices` and `client.WithAllowedUnconfirmedServices`; see the README). A service the list does not allow is refused before it is sent: the command exits `12` with kind and code `policy_denied`, and the JSON error object names the service and where it was for (`reason`, `operation`, `service`, `target`: [json-output.md](json-output.md)). A command whose result has several parts reports a refused part in that part, and exits `7` (`discover --names`). An allow-list that cannot be used exits `3` and sends nothing: a service name or number that is not one of its kind, an empty value, a list together with the `--allow-no-…` flag of its kind, or the file together with the flags is `invalid_input`; a file that cannot be read is `input_file_open_failed`; a file that is not JSON, has an unknown field, an empty list, both forms for one kind, or restricts nothing is `invalid_config`. Without these flags there is no allow-list. The operation classes of go-bacnet still apply: `reinitialize` and `comm-control` need `--yes-i-am-sure` (`2`) whatever the list allows.

**BACnet/SC:** with `--sc-hub` a command runs as a node of that hub function, and waits for the hub connection before it sends anything: at most `--sc-connect-wait` milliseconds (10000 by default), less when every hub function (`--sc-hub`, and `--sc-failover-hub`) has already failed. No connection exits `4`:

- `sc_peer_certificate`: bacnetctl refused the hub's operational certificate (not valid now, not signed directly by a certificate of `--tls-ca`, signed with MD5 or SHA-1, or, with `--sc-strict-x509`, refused by Go's chain validation), or the connection was not TLS 1.3.
- `sc_refused`: the hub refused bacnetctl: its certificate in the TLS handshake (a TLS alert), or its Connect-Request with a BVLC-Result NAK.
- `sc_connect_failed`: everything else: the hub cannot be reached, does not answer within the connect wait, or closes the connection without a reason. A hub function that refuses a node by its admission decision closes the connection, so that is `sc_connect_failed` too, and so is a node over the `--max-connections-per-certificate` of `sc hub run`.

Settings that cannot work exit `3` and connect to nothing: `--sc-hub` that is not a `wss://` URI, `--sc-failover-hub` without `--sc-hub`, a missing `--tls-cert`, `--tls-key`, `--tls-ca` or `--sc-uuid`, a Device UUID that is not one, a BACnet/IP address (`--device 10.0.0.1`) where a VMAC is needed or a VMAC without `--sc-hub`, and the flags of the BACnet/IP socket with `--sc-hub` (`--bbmd`, `--interface`; for `server run` also `--listen`, `--port` and `--bbmd`; `bbmd bdt` and `bbmd fdt` altogether), and a `--max-connections-per-certificate` over 511 are `invalid_input`. A credential file that cannot be read is `input_file_open_failed`; a certificate that does not match its key, a `--tls-ca` file without a PEM certificate, or one with a certificate that does not parse, is `invalid_config`. The key file is read, never printed. `sc hub run` ends like `server run`: exit `0` on Ctrl-C, SIGTERM or `--duration`; an address another program holds is `4` (`transport_port_in_use`).

**`--debug`:** adds the diagnostics of the BACnet client and, after a fatal error, the chain of causes (`cause: …` lines) on stderr. It does not change stdout or the exit code.

**Organisation table:** these codes follow the OT Fabric CLI exit-code table. bacnetctl does not use `1` and `9`: they keep their organisation meaning and are not reused for anything else. `11` and `12` are for the tool to define: bacnetctl does not use `11`, and uses `12` for a refusal of the allow-list, as profinetctl does.

**Format variable:** `BACNETCTL_FORMAT` is the name to use; `BACNETCTL_OUTPUT_FORMAT` stays accepted. When both are set, `BACNETCTL_FORMAT` wins.
