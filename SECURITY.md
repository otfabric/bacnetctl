# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in `bacnetctl`, please report it responsibly.

**Do not open a public GitHub issue for security vulnerabilities.**

Instead, please email **security@otfabric.io**, or open a private advisory on GitHub (the [Security](https://github.com/otfabric/bacnetctl/security) tab → **Advisories** → **Report a vulnerability**), with:

- A description of the vulnerability
- Steps to reproduce the issue
- The affected version(s) (`bacnetctl version` output)
- Any potential impact you've identified

We will acknowledge your report within 48 hours and aim to provide a fix or mitigation within 7 days for critical issues.

## Supported Versions

| Version | Supported |
|---------|-----------|
| Latest release | Yes |
| Older releases | Best effort |

## Security Considerations

### BACnet/IP Has No Built-In Security

BACnet/IP carries no authentication and no encryption: anyone who can reach a device on UDP port 47808 can read it, write to it and restart it, and anyone on the path can read or alter the traffic. `bacnetctl` does not change that. BACnet Secure Connect does: see [BACnet/SC](#bacnetsc).

### BACnet/SC

With `--sc-hub` bacnetctl runs over BACnet Secure Connect: TLS 1.3 with mutual authentication through a hub function (go-bacnet's `sc` and `scws`). What it protects depends on the credentials:

- **The private key** (`--tls-key`) is read from its file and never printed, logged or put in an error message. Keep the file readable by its owner only
- **`--tls-ca`** decides whom bacnetctl trusts: a peer whose certificate is valid and signed directly by one of those issuer certificates is accepted, as ANSI/ASHRAE 135-2024 AB.7.4 asks. Nothing else of the issuer certificate is checked: an expired issuer certificate, or one without the CA flag, still admits the peers it signed. Remove an issuer you no longer trust from the file. `--sc-strict-x509` adds Go's chain validation (issuer validity, CA flag, key usage, name constraints) as hardening. A peer certificate signed with MD5 or SHA-1 is refused in both modes (RFC 8446 §4.4.2.4). Use the CA of the site, not a shared or test CA
- **`sc hub run`** admits every node whose certificate its CA signed, and forwards their messages to every other node. It is for tests: keep it on loopback (its default) or a test network, with a test CA
- **One certificate can hold every place of `sc hub run`, unless you set a limit.** Other nodes then cannot connect until places are free; those already connected stay so. `--max-connections-per-certificate N` limits the nodes connected at once with the same certificate. It has to be set: the default, 0, gives no protection, because a limit would disconnect nodes that share a certificate. It counts certificates, not who holds them, so several certificates together can still fill the hub, and it does not bound TLS handshakes. go-bacnet's [SECURITY.md](https://github.com/otfabric/go-bacnet/blob/main/SECURITY.md) has the details
- A peer's address, certificate subject and other text it sends are printed as they arrive in JSON, and with control characters escaped in text and table output and on stderr

- **Use it only on devices and networks you own or are authorized to work on**
- **Keep building automation traffic on isolated, trusted networks**; never expose UDP port 47808 to the Internet
- A device has no way to tell bacnetctl from its own management system: what you send is carried out

### Commands That Change a Device

- **`write`** changes a property. Written to a present value it starts and stops equipment, moves valves and dampers and changes setpoints; with `--priority` it overrides the control program until that priority is relinquished. Know what an object controls before writing to it. Everything is validated before anything is sent, and a write is sent exactly once (never retried)
- **`release`** relinquishes a command priority: the object takes the value of the next priority, or its relinquish default
- **`ack`** acknowledges an alarm: the device records it, with the source you give, and stops presenting the alarm as unacknowledged
- **`time sync`** changes the clock of a device, or with `--broadcast` of every device that hears it. Schedules, trend logs and alarm time stamps follow the clock
- **`file put`** writes a file object, which can hold a configuration or a program the device acts on
- **`reinitialize`** restarts a device, or runs a step of its backup and restore procedure. While a controller restarts it controls nothing
- **`comm-control`** silences a device: it drops out of the management system, and its alarms are not delivered

`reinitialize` and `comm-control` refuse to run without `--yes-i-am-sure` and send nothing then. That flag has no environment variable.

When no acknowledgement arrives for one of these requests, the device may or may not have carried it out. bacnetctl reports that as "outcome unknown" (exit code 5) and never sends the request a second time.

### Passwords Travel in Clear Text

A device can ask for a password in ReinitializeDevice and DeviceCommunicationControl. BACnet sends it as plain text in the request: anyone who can capture the traffic can read it. Treat such a password as a guard against accidents, not as a secret.

- Give it in a file, `--password-file FILE` or `--password-file -` (stdin), or with the environment variable `BACNETCTL_PASSWORD_FILE` (the file) or `BACNETCTL_PASSWORD` (the password). These keep it out of the shell history and the process list. Keep the file readable by its owner only. One line break at its end is not part of the password; a file of more than 4096 octets is refused before anything is sent
- `--password` still works but is deprecated: it puts the password on the command line, where the shell history and the process list keep it, and bacnetctl warns about it on stderr. Both flags, or both variables, are refused
- bacnetctl never prints the password: not in results, not in errors, not with `--debug`, and not in `--help` (the variable is read when the command runs, not shown as the default of the flag)
- `decode` does not show the password of a decoded device management request either; the hex you give it still contains it

### Commands That Are Read-Only but Not Invisible

- **`discover`**, **`whohas`** and **`router list`** broadcast. Every device on the network, and on the networks behind its routers and BBMDs, receives the request, and many answer. On a large or fragile network (MS/TP segments behind routers) a global Who-Is causes a burst of traffic: limit it with `--low` / `--high`, `--network` or `--target`. With `--target`, only the answers that come from the target's address are listed; an answer from another address is left out
- **`--bbmd`** registers this computer as a foreign device with a BBMD. The registration appears in the BBMD's foreign device table and lapses with its time-to-live
- **`monitor`** creates subscriptions on a device, which has a limited number of them. bacnetctl cancels its subscriptions when it ends; if it is killed, they lapse with their lifetime (`--lifetime`)
- **`objects`**, **`describe`** and **`trend --all`** send many requests. A small controller serves them at the expense of its other communication

### Listening

- **`discover`**, **`whohas`**, **`events`** and **`router list`** bind UDP port 47808 on **all network interfaces** for as long as they run, and accept datagrams from any address, as BACnet requires. These commands serve no requests: they acknowledge a confirmed notification that is addressed to them, and reject any other confirmed request
- **`server run`** is a BACnet device: see [Serving a Simulated Device](#serving-a-simulated-device)
- The other commands bind a free UDP port for the duration of one invocation
- **Addresses of discovered devices are claims.** BACnet/IP authenticates nobody, and a message that a BBMD forwarded names the address of its sender, or of the router in front of it, in its content. `discover` and `router list` show that address, and `discover --names` reads from it, without checking it first. Whoever can send bacnetctl a datagram can name another node, so check an address before you write to it

### Serving a Simulated Device

`server run` serves one BACnet device with go-bacnet's server. It binds UDP port 47808 on **all network interfaces** unless `--listen` and `--port` say otherwise, broadcasts an I-Am when it starts, and answers every client that reaches it.

- **Anyone who reaches it can change it.** Writes, CreateObject, DeleteObject, AtomicWriteFile, AddListElement and RemoveListElement are carried out for any client. `--read-only` refuses every request that changes the device: writes, AtomicWriteFile, object creation and deletion, AcknowledgeAlarm, DeviceCommunicationControl, ReinitializeDevice, time synchronization, and with `--bbmd` the deletion of a foreign device. A write of the BDT is refused with or without it. COV subscriptions, foreign device registrations (both bounded, and ending with their lifetime), I-Am and routes stay possible. A write or delete is printed as a record, with the value the client sent, refused or not, unless the server refuses it for another reason first (an unknown object, an object that cannot be deleted). The record of a created object does not hold its initial values. An AcknowledgeAlarm, a DeviceCommunicationControl, and a foreign device registration or deletion that are carried out leave no record
- **Device management.** Without `--password`, DeviceCommunicationControl and ReinitializeDevice are accepted from anyone: with disable-initiation a client stops the served device from initiating messages (I-Am, COV and event notifications) for a duration or until enabled again. DISABLE is refused with service-request-denied, as go-bacnet's [server support table](https://github.com/otfabric/go-bacnet/blob/main/docs/SERVER_SUPPORT.md) records. ReinitializeDevice is acknowledged and printed; the process does not restart. The password travels in clear text like any BACnet password (see above); give it with `--password-file`, `BACNETCTL_SERVER_PASSWORD_FILE` or `BACNETCTL_SERVER_PASSWORD` to keep it out of the shell history (`--password` is deprecated). bacnetctl never prints it
- **Event notifications.** They go to the recipients that clients enter in a Notification Class. For a recipient given by its device identifier whose I-Am a BBMD forwarded, the served device first sends a ReadProperty to the address the message names, and notifies only the node that answers as that device. That proves where it is reached, not who it is
- **Identity.** A device instance must be unique in a BACnet internetwork. A served device with the instance of a real one confuses every client that finds both. Keep it on loopback (`--listen 127.0.0.1`) or a test network, and pick an instance with `--instance`
- **BBMD.** With `--bbmd` it also forwards broadcasts to the BBMDs of `--bdt` and, unless `--no-foreign-devices`, accepts foreign device registrations from any address. Broadcasts from that subnet then reach the peers, and the other way round. `--read-only` does not refuse registrations
- **Foreign devices and peer BBMDs.** The BBMD knows a peer by its `--bdt` entry only. When foreign devices are allowed and the entries have a mask of all ones (the default), it does not recognise a registration that comes from the broadcast address of a peer's subnet, and forwarded broadcasts can then be repeated between the BBMDs until that registration ends. Give `--no-foreign-devices` wherever no foreign device is needed. Where one is needed, let only known addresses reach the UDP port, with a filter at the network boundary. Do not change a mask for this purpose: it selects how broadcasts are distributed, and the tables of both BBMDs must agree
- **Bounds.** Requests are decoded under go-bacnet's limits: `--max-apdu` and `--max-segments` bound what a client can make it reassemble. A device file is read up to 16 MiB, and one that cannot be served is refused before anything is bound
- **State is in memory.** Nothing a client does is written to disk: the device file is not changed

### Output

- Command output contains device addresses, object names, process values and network topology, which may be sensitive operational data. Be careful when storing or sharing it
- The strings of a device or a client (names, descriptions, character string values, messages) are what it sent. In text and table output, and on stderr, their control characters, the bidirectional controls and octets that are not UTF-8 are written as escapes (`\x1b`, `\n`, `\u202e`, `\xff`), so that what is printed is shown and does not act on the terminal. JSON output keeps the strings as they are: a program that shows them on a terminal has to do the same
- `file get` writes what the device sends to the path you name, and overwrites an existing file. `--max-size` bounds it (16 MiB by default, at most 4294967295 octets, on 32-bit platforms too); a larger file is not written
- `--debug` logs the diagnostics of the BACnet client to stderr: addresses and message kinds, no payloads

### Privileges

`bacnetctl` needs no elevated privileges: UDP port 47808 is above 1024. A host firewall may have to allow incoming UDP on that port for `discover` and `events`.

### Verifying Downloads

Release archives are published with SHA-256 checksums. Verify them as shown in the [installation instructions](README.md#installation) before installing.
