# `--format json` field conventions

These conventions are a **stable contract** for scripting. Field names are snake_case. A breaking change to a name or shape is called out in the release notes.

## General

| Concept | JSON fields |
|--------|-------------|
| Device address | `target`: `host:port` of the device, followed by ` net N mac HEX` for a device behind a router. Over BACnet/SC (`--sc-hub`) every address is a VMAC, `vmac:` and twelve hex digits (`"vmac:024f738fb4b3"`): `target`, `address`, `from`, `router` and the `address` of a refused request's `target` |
| Object | `object` (name, `"analog-input:1"`), `object_type` (number, `0`) and `instance` (number, `1`). An object type without a name is its number: `"300:1"` |
| Property | `property` (name, `"present-value"`), `property_id` (number, `85`) and, when an array index was used, `index`. A property without a name is its number as a string |
| Value | a **Value** object, below |
| Enumerations in results | the name and the number side by side: `event_state` / `event_state_id`, `segmentation` / `segmentation_id`, `units` / `units_id` |
| Times | `timestamp`: when bacnetctl printed the record, RFC 3339 with milliseconds, UTC. That is not the time of arrival: a notification that waited in the queue is stamped later, and the order of records holds per object only. Time stamps **of the device** (`event_time`, `time_stamps`, the `timestamp` of a trend log record, `local_date`, `local_time`) are text as the device sent them: its local time, without a zone |
| Durations | `duration_ms`, `rtt_ms` (numbers, milliseconds with fractions) |
| Strings of a device or a client | as they were sent, control characters included. Only text and table output, and stderr, write those as escapes (`\x1b`, `\n`, `\u202e`) |
| Repeated rows | `devices`, `objects`, `rows`, `properties`, `alarms`, `records`, `routers`, `entries`, `names`: **arrays of objects**, empty arrays rather than null |
| A row that failed | `error` object (`kind`, `code`, `message`, `bacnet`); omitted when the row is fine |
| Fatal error | one object `{"error": {"kind", "code", "message", "bacnet"}}` (a refusal of the allow-list: `reason`, `operation`, `service`, `target` instead of `bacnet`) on stdout, nothing else, also when the invocation itself is wrong (an unknown flag, a missing argument) and JSON was asked for with `--format json` or `BACNETCTL_FORMAT=json`; see [exitcodes.md](exitcodes.md) |

## Value

One BACnet value. Used wherever a property value appears.

| Field | Meaning |
|-------|---------|
| `type` | `null`, `boolean`, `unsigned`, `signed`, `real`, `double`, `octet-string`, `character-string`, `bit-string`, `enumerated`, `date`, `time`, `object-identifier`, `list`, `time-stamp` or `context` |
| `value` | a native JSON type: `null`; a boolean; a number for `unsigned`, `signed`, `real`, `double` and `enumerated`; a string for the others (below); an array of **Value** objects for `list` |
| `name` | `enumerated`: the name of the value, where bacnetctl knows the enumeration of the property (`"active"`, `"degrees-celsius"`, `"high-limit"`) |
| `bits` | `bit-string`: the names of the bits that are set, where bacnetctl knows the bits of the property (`status-flags`, `event-enable`, `acked-transitions`, `limit-enable`, `protocol-services-supported`, `protocol-object-types-supported`). An empty array means that no bit is set; the field is absent when the bits have no names |
| `unit` | the symbol of the engineering unit (`"°C"`, `"%RH"`, `"kW"`), on a present value that was read together with `units` |
| `object_type`, `instance` | `object-identifier`: the numbers of the identifier |
| `tag` | the context tag number of an element of a constructed value |

Strings: `character-string` is the text in UTF-8; `octet-string` and `context` are hex (`"0a1b2c"`); `bit-string` is ones and zeros, first bit first (`"1011"`); `date` is `YYYY-MM-DD` with `*` for an unspecified field; `time` is `HH:MM:SS.hh`; `object-identifier` is `type:instance`; `time-stamp` is a time, `"sequence N"` or a date and time.

A `real` or `double` that is not a number (`NaN`, `+Inf`, `-Inf`) is written as that string, since JSON has no such numbers.

A list (an array or list property, or a constructed value) is `type` `list` with its elements as `value`. An element under a context tag has `tag`; when it is a primitive its type is not on the wire, and it is `type` `context` with its octets as hex.

```json
{"type": "real", "value": 21.5, "unit": "°C"}
{"type": "enumerated", "value": 1, "name": "active"}
{"type": "bit-string", "value": "1000", "bits": ["in-alarm"]}
{"type": "object-identifier", "value": "analog-input:1", "object_type": 0, "instance": 1}
{"type": "list", "value": [{"type": "null", "value": null}, {"type": "real", "value": 22.5}]}
```

## Error object

Used for a fatal error (`{"error": {…}}`) and for a row that failed.

| Field | Meaning |
|-------|---------|
| `kind` | `usage`, `invalid_input`, `transport`, `timeout`, `device_error`, `protocol`, `unsupported`, `output`, `internal`, `interrupted` or `policy_denied` |
| `code` | stable code; see [exitcodes.md](exitcodes.md) |
| `message` | text for people; do not parse it. In a row it is short: the name of the BACnet error |
| `bacnet` | what the device answered, for `device_error` and for `outcome_unknown` after an Abort: `pdu` (`"error"`, `"reject"` or `"abort"`); for an error `class`, `class_id`, `code`, `code_id` (`"property"`, `2`, `"unknown-property"`, `32`); for a reject or an abort `reason`, `reason_id` |
| `reason` | `"policy_denied"` when the allow-list (`--allow-*`) refused the request; nothing was sent. The fields below come with it |
| `operation` | the service that was refused, by its name in BACnetServicesSupported (`"write-property"`, `"who-is"`; `"confirmed-service-N"` for a choice without a name) |
| `service` | `choice` (the service choice, `15`) and `confirmed` (`true` for a confirmed service) |
| `target` | where the request was for: `address` (the IP address and port it would have been sent to, `vmac:HEX` over BACnet/SC; omitted when there was none), `network` and `mac` for a device behind a router (`network` alone for a broadcast on a remote network), `broadcast` (`true` for a broadcast) |

```json
{
  "error": {
    "kind": "device_error",
    "code": "unknown_object",
    "message": "the device refused the request: unknown-object (error class object)",
    "bacnet": {"pdu": "error", "class": "object", "class_id": 1, "code": "unknown-object", "code_id": 31}
  }
}
```

A refusal of the allow-list (exit `12`):

```json
{
  "error": {
    "kind": "policy_denied",
    "code": "policy_denied",
    "message": "refused by the allow-list: write-property (confirmed service 15) to 127.0.0.1:47809; nothing was sent",
    "reason": "policy_denied",
    "operation": "write-property",
    "service": {"choice": 15, "confirmed": true},
    "target": {"address": "127.0.0.1:47809"}
  }
}
```

## Results

| Command | Shape |
|---------|-------|
| `discover` | `mode` (`"broadcast"` or `"unicast"`), `target` (with `--target`), `duration_ms`, `count`, `devices`: `instance`, `address` (where the I-Am came from: the device, or its router), `network` and `mac` (a device behind a router), `vendor_id`, `max_apdu`, `segmentation`, `segmentation_id`; with `--names` also `name`, `vendor_name`, `model_name`, or `error` |
| `whohas` | `mode`, `target`, `query`, `duration_ms`, `count`, `objects`: the **object** fields, `name`, `device` (instance), `address`, `network`, `mac` |
| `read` | `target`, `service` (`"read-property"` or `"read-property-multiple"`), `count`, `failed`, `rows`: the **object** and **property** fields and either `value` or `error` |
| `describe` | `target`, the **object** fields, `name`, `count`, `failed`, `properties`: rows as of `read` |
| `objects` | `target`, `device`, `total` (objects of the device), `count` (objects listed), `failed`, `objects`: the **object** fields, `name`, and with `--values` `present_value` (a **Value**), `units`, `units_id`, `status_flags` (the flags that are set; empty when none is), `description`; `error` when the name could not be read. A property the object does not have is omitted |
| `device` | `target`, the **object** fields of the Device object, `name`, `description`, `location`, `vendor_name`, `vendor_id`, `model_name`, `serial_number`, `firmware_revision`, `application_software_version`, `system_status`, `system_status_id`, `protocol_version`, `protocol_revision`, `max_apdu`, `segmentation`, `segmentation_id`, `max_segments`, `apdu_timeout_ms`, `apdu_retries`, `database_revision`, `local_date`, `local_time`, `utc_offset_minutes`, `object_count`, `services_supported`, `object_types_supported` (arrays of names). A property the device does not have is omitted, and so is a number the device sent wider than 32 bits |
| `write` (one property), `release` | `target`, the **object** and **property** fields, `value` (what was written), `priority` (when given), `status` (`"written"` or `"relinquished"`), `rtt_ms` |
| `write` (several properties) | `target`, `service` (`"write-property-multiple"`), `count`, `failed` (0 or 1: the device stops at the first write it refuses), `not_written` (the writes after that one), `rtt_ms`, `writes`: the **object** and **property** fields, `value`, `priority` (when given), `status` (`"written"`, `"relinquished"`, `"failed"` or `"not-written"`) and, on the failed one, `error`. The shape follows the number of `OBJECT PROPERTY VALUE` groups on the command line, not the outcome |
| `create`, `delete` | `target`, the **object** fields (of `create`: the identifier the device answered, which holds the instance it chose), `status` (`"created"` or `"deleted"`), `rtt_ms` |
| `monitor` (stream) | one object per notification (JSON Lines): `timestamp`, `source` (`"cov"` or `"poll"`), `device` (the device that sent it; COV only), the **object** fields, `time_remaining` (seconds the subscription has left; COV only), `values`: the **property** fields and `value`; `gap` when notifications before this one were lost |
| `alarms` | `target`, `service` (`"get-event-information"` or `"get-alarm-summary"`), `count`, `alarms`: the **object** fields, `event_state`, `event_state_id`, `unacknowledged` (transitions: `"to-offnormal"`, `"to-fault"`, `"to-normal"`), and with GetEventInformation `notify_type`, `notify_type_id`, `event_enable`, `time_stamps` (three, as text), `priorities` (three numbers) |
| `ack` | `target`, the **object** fields, `state`, `state_id`, `time_stamp` (of the event that was acknowledged), `source`, `status` (`"acknowledged"`), `rtt_ms` |
| `events` (stream) | one object per notification (JSON Lines): `timestamp`, `from` (address), `confirmed`, `device`, the **object** fields, `event_type`, `event_type_id`, `notify_type`, `notify_type_id`, `from_state`, `to_state`, `to_state_id`, `priority`, `notification_class`, `ack_required`, `message`, `event_time` (what `ack` needs), `gap` |
| `trend` | `target`, the **object** fields, `total` (records in the buffer, when the device says), `start`, `count`, `partial` (more records follow), `records`: `position`, `timestamp`, `kind` (`"value"`, `"status"`, `"failure"`, `"time-change"`; `"values"` for a trend log multiple, `"event"` for an event log), `value` (a **Value**), `values` (the **Value** of each logged property of a trend log multiple; a failed read is the error code as an enumerated **Value**), `event` (of an event log: `event_object`, `event_type`, `from_state`, `to_state`, `notification_class`, `priority`, `message`), `status_flags` |
| `file get`, `file put` | `target`, `direction` (`"download"` or `"upload"`), the **object** fields, `length`, `sha256`, `path`, `requests` (upload), `duration_ms` |
| `time sync` | `target` (the device, or `"broadcast"`), `service` (`"time-synchronization"` or `"utc-time-synchronization"`), `time` (as sent), `status` (`"sent"`) |
| `router list` | `mode`, `target`, `duration_ms`, `count`, `routers`: `network`, `router` (address), `state` (`"available"`, `"busy"`, `"rejected"`, `"expired"`) |
| `bbmd bdt`, `bbmd fdt` | `bbmd`, `table` (`"bdt"` or `"fdt"`), `count`, `entries`: `address` and `mask` (BDT) or `ttl` and `remaining` in seconds (FDT) |
| `reinitialize`, `comm-control` | `target`, `request` (`"reinitialize-device"` or `"device-communication-control"`), `state`, `duration_minutes` (when given), `status` (`"acknowledged"`), `rtt_ms`. The password is never part of any output |
| `server run` (stream) | one object per record (JSON Lines): `timestamp`, `event` (`"listening"`, `"write"`, `"create"`, `"delete"`, `"reinitialize"`, `"time-sync"`; with `--read-only` also `"acknowledge"`, `"comm-control"`, `"fd-delete"`, `"bdt-write"`), `gap` when records before this one were lost. **listening** (the first record): `address` (the bound `host:port`; over BACnet/SC the VMAC of the device's node, `vmac:HEX`), `hub` (over BACnet/SC: the URI of the hub function the node is connected to), `name`, `objects` (count, the Device included), the **object** fields of the Device object. **write**: the **object** and **property** fields, `value` (a **Value**: what the client wrote), `priority` (when the request carried one), `status` (`"allowed"`, or `"refused"` with `--read-only`; an allowed write can still be refused by the object). **create**: the **object** fields; `status` is `"refused"` with `--read-only` (`instance` is 4194303 when the refused request named none) and absent when the object was created. **delete**: the **object** fields, `status`. **reinitialize**: `state`, `status` (`"allowed"`, or `"refused"` for the backup and restore states, which the simulated device answers with services/service-request-denied, and for every state with `--read-only`). **time-sync**: `time` (as sent, `YYYY-MM-DD HH:MM:SS.hh`), `utc`, `status` (`"refused"`, only with `--read-only`). Requests that are printed only when `--read-only` refuses them, `status` always `"refused"`: **acknowledge** (AcknowledgeAlarm): the **object** fields, `state` (the event state it is for); **comm-control** (DeviceCommunicationControl): `state`; **fd-delete** (Delete-Foreign-Device-Table-Entry) and **bdt-write** (Write-Broadcast-Distribution-Table): `address`, who sent it. The password is never part of any output |
| `sc uuid` | `uuid`: a new Device UUID, 8-4-4-4-12 hex |
| `sc connect` | `hub` (the URI of the hub function that admitted the node), `vmac` (the node's own VMAC), `status` (`"primary"` or `"failover"`), `duration_ms`, `peer`: the **BACnet/SC peer** (the hub function) |
| `sc hub run` (stream) | one object per record (JSON Lines): `timestamp`, `event`, `gap` when records before this one were lost. **listening** (the first record): `address` (the TCP `host:port` it accepts on), `vmac` and `device_uuid` (the hub function's own). Every other record is a fact of the hub function, `event` its kind: `"admitted"`, `"refused"`, `"closed"`, `"nak-sent"`, `"nak-received"`, `"malformed"`, `"limit"`; with `connection` (a number per connection, from 1), `peer`: the **BACnet/SC peer** (the node), and `error` (why: the refusal, the close, the NAK, the message or the limit; omitted when there is none). A connection over `--max-connections-per-certificate` is a `"limit"` with `error` `"sc: too many connections with this certificate"`. A TLS handshake that fails never reaches the hub function: it gives no record |
| `server example` | not a result: the device file of the built-in example device (indented JSON, whatever `--format` says); its fields are in the README |
| `decode` | `length`, `layers`: `layer` (`"bvlc"`, `"npdu"`, `"apdu"`, `"service"`), `summary`, `fields` (`name`, `value`: a string, number or boolean); `error` when decoding stopped before the end. The fields of a layer are for reading: their names and values follow the frame, and are not part of the contract |
| `types`, `properties` | `what` (`"object-types"` or `"properties"`), `count`, `names`: `id`, `name`, `alias` |
| `version` (`--json`, or `--format json`) | one line, keys in this order: `name`, `version` (no leading `v`; `"dev"` for a build without one), `tag` (`""` for a build that is not a release), `commit` (`"unknown"` when not recorded; `-dirty` for a modified tree), `built` (RFC 3339 UTC, or `"unknown"`), `libraries` (the OT Fabric libraries the binary is built on, sorted: `name`, `version`; `[]` when none), `go`, `platform` (`os/arch`). Every key is always present |

**BACnet/SC peer** (`peer` of `sc connect` and `sc hub run`): what the connection says about the other side, as far as it is known. `vmac` and `device_uuid` (from its Connect-Request or Connect-Accept), `remote_address` (its network address: not authenticated), `certificate` (the operational certificate it presented: `subject`, `issuer`, `not_after` RFC 3339 UTC, `sha256` the fingerprint of the DER as hex), and `capabilities` once its Connect-Request or Connect-Accept was read: `hello` (it sent a well-formed Hello header option, ANSI/ASHRAE 135-2024 AB.2.3.1.2) and `identity_relay` (the identity-relay bit of that option). A peer that predates protocol revision 29, or one run with `--sc-legacy-hello` (bacnetctl itself included), sends no Hello option: both are `false`. bacnetctl's node and `sc hub run` send one by default, so a bacnetctl peer shows `hello: true`, `identity_relay: false`. A field that is not known is omitted.

## Streams and stderr

- A streaming command (`monitor`, `events`, `server run`, `sc hub run`) writes **compact** JSON, one object per line; every other command writes **one** indented JSON document.
- Progress, summaries and the `--debug` diagnostics go to **stderr**, as text, in every format. stdout holds nothing but the result.
- `file get --output -` is the exception that proves the rule: the file content takes stdout, and the result goes to stderr.
