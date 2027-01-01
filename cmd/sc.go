// SPDX-License-Identifier: MIT

package cmd

import (
	"context"
	"fmt"

	"github.com/otfabric/bacnetctl/internal/bac"
	"github.com/otfabric/bacnetctl/internal/cli"
	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/errs"
	"github.com/otfabric/bacnetctl/internal/format"
	"github.com/otfabric/bacnetctl/internal/runner"
	"github.com/otfabric/bacnetctl/internal/types"
	"github.com/spf13/cobra"
)

// scTransport is the paragraph about BACnet/SC that the sc commands share.
const scTransport = `BACnet/SC (Annex AB) carries BACnet over secure WebSockets: TLS 1.3 with mutual
authentication, through a hub function. bacnetctl's node presents --tls-cert with its key
--tls-key, accepts a peer whose certificate is valid and signed directly by one of the
issuer certificates in --tls-ca (ANSI/ASHRAE 135-2024 AB.7.4; nothing else of the issuer
certificate is checked unless --sc-strict-x509), and identifies itself with --sc-uuid, its
Device UUID (bacnetctl sc uuid makes one; keep it). It sends the Hello header option in its
Connect-Request or Connect-Accept unless --sc-legacy-hello, for a peer that predates
protocol revision 29. The key file is read, never printed.`

func newSCCmd() *cobra.Command {
	return group("sc", "BACnet/SC: connect to a hub function, or run one",
		`Commands for BACnet Secure Connect. Every client command and "server run" also runs over
BACnet/SC when --sc-hub names a hub function: the addresses are then VMACs, written
vmac: and twelve hex digits (vmac:024f738fb4b3), in arguments and in results.

`+scTransport,
		newSCUUIDCmd(), newSCConnectCmd(), group("hub", "Run a BACnet/SC hub function",
			`Run a BACnet/SC hub function on this computer: for testing BACnet/SC nodes, bacnetctl
itself among them, without a building's hub.`, newSCHubRunCmd()))
}

func newSCUUIDCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uuid",
		Short: "Make a Device UUID for --sc-uuid",
		Long: `Print a new random Device UUID (RFC 4122 version 4) for --sc-uuid or BACNETCTL_SC_UUID.
A Device UUID identifies a device for as long as it exists (AB.1.5.3): make one for each
installation of bacnetctl and keep it, rather than a new one for every command.`,
		Example: `
  # Make one and keep it in the environment
  export BACNETCTL_SC_UUID=$(bacnetctl sc uuid)
`,
		Args: cobra.NoArgs,
	}
	cfg := config.SCUUIDConfig{OutputFormat: textFormat}
	wire(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runner.RunFormattedChecked(cmd, cfg.OutputFormat,
			func() error { return nil },
			func(context.Context) (any, error) { return bac.SCUUID() })
	}
	return cmd
}

func newSCConnectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Connect to a hub function and describe the connection",
		Long: `Connect bacnetctl's node to the hub function at --sc-hub (or, while that cannot be
reached, --sc-failover-hub), print what the connection says about the hub, and disconnect:
the hub's VMAC and Device UUID, its address, its certificate, and the capabilities it
announced in the Hello header option of its Connect-Accept (AB.2.3.1.2). A hub that
predates protocol revision 29 sends no Hello option. bacnetctl's node sends one, announcing
no capability, unless --sc-legacy-hello.

` + scTransport + `

An --tls-ca file without a certificate, or with one that does not parse, is exit code 3
(invalid_config).

No hub connection within --sc-connect-wait is exit code 4: sc_connect_failed when the
hub cannot be reached or does not answer, sc_peer_certificate when the hub's certificate
is refused, sc_refused when the hub refuses bacnetctl's certificate or its
Connect-Request. A hub that closes the connection without a reason is sc_connect_failed.`,
		Example: `
  # Is the hub there, and what does it announce?
  bacnetctl sc connect --sc-hub wss://hub.example:4443/ --tls-cert node.pem --tls-key node.key \
    --tls-ca ca.pem --sc-uuid 6f1c2d3e-4f50-4172-8394-a5b6c7d8e9fa

  # The same, as JSON
  bacnetctl sc connect --sc-hub wss://hub.example:4443/ --format json
`,
		Args: cobra.NoArgs,
	}
	cfg := config.SCConnectConfig{OutputFormat: textFormat}
	wire(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		cfg.Debug = cli.Debug(cmd)
		return runner.RunFormattedChecked(cmd, cfg.OutputFormat,
			func() error { return bac.CheckSCConnect(&cfg) },
			func(ctx context.Context) (any, error) { return bac.SCConnect(ctx, &cfg, cmd.ErrOrStderr()) })
	}
	return cmd
}

func newSCHubRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a hub function and print its connections",
		Long: `Run a BACnet/SC hub function (go-bacnet's sc.Hub) on --listen until interrupted (Ctrl-C
or SIGTERM), or until --duration seconds have passed. It accepts the hub connections of
nodes whose certificate is signed directly by one of --tls-ca, and forwards their
messages: unicast to the node with the destination VMAC, broadcast to every other node.
It admits every such node, and includes the Hello header option in every Connect-Accept
unless --sc-legacy-hello. Its own VMAC is random.

--listen is host:port; without it the hub listens on loopback, on a free port. Nodes
connect to wss://ADDRESS/ with any path.

The hub function has 1024 places. By default one certificate can hold all of them, and
other nodes then cannot connect. --max-connections-per-certificate N admits at most N
nodes at once with the same certificate. Set it to the largest number of nodes that share
a certificate, 1 where none do: with a smaller number the nodes over it are refused. For a
while up to 2N connections can be open with a certificate, so that nodes can connect again
before the hub knows that their earlier connections are lost; N is therefore at most 511.
A renewed certificate counts apart from the one before it. A node over the limit is
disconnected without a reason (sc_connect_failed for bacnetctl) and gives a limit record.

` + scTransport + `

stdout gets one record when the hub listens (its address, VMAC and Device UUID) and one
for every connection admitted, refused or closed, every NAK, malformed message and limit:
with the node's VMAC, Device UUID, address and certificate, and the capabilities its
Hello header option announced. One line with --format text, one JSON object per line
with --format json, one row with --format table. The start line and a summary go to
stderr. Ctrl-C ends the command normally: exit code 0. An address that is in use is exit
code 4.`,
		Example: `
  # A hub on loopback, on a free port; the listening record says which
  bacnetctl sc hub run --tls-cert hub.pem --tls-key hub.key --tls-ca ca.pem \
    --sc-uuid 0b5e0f43-7d6a-4c8e-9f12-3a4b5c6d7e8f

  # On every address, port 4443, as JSON Lines
  bacnetctl sc hub run --listen :4443 --format json

  # Every node has a certificate of its own: one connected node for each
  bacnetctl sc hub run --listen :4443 --max-connections-per-certificate 1
`,
		Args: cobra.NoArgs,
	}
	cfg := config.SCHubRunConfig{OutputFormat: textFormat}
	wire(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runner.RunStream(cmd, cfg.OutputFormat,
			func() error { return bac.CheckSCHub(&cfg) },
			func(ctx context.Context, out *format.StreamWriter) (int, error) {
				summary, err := bac.HubRun(ctx, &cfg, cmd.ErrOrStderr(), func(r *types.SCHubRecord) error { return out.Write(r) })
				if summary.Address != "" {
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), summary)
				}
				if err != nil {
					return 0, err
				}
				return errs.ExitOK, nil
			})
	}
	return cmd
}
