// SPDX-License-Identifier: MIT

package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/otfabric/bacnetctl/internal/errs"
	"github.com/otfabric/bacnetctl/internal/format"
	"github.com/otfabric/bacnetctl/internal/types"
)

// RenderFatal renders a fatal error to stdout/stderr and returns the process exit code (no os.Exit).
func RenderFatal(inv *Invocation, err error, stdout, stderr io.Writer, debug bool) int {
	code := fatalExitCode(err)
	if inv != nil && inv.HasOutputFormat && inv.OutputFormat == format.FormatJSON {
		if err := writeFatalJSON(stdout, stderr, err, debug); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: failed to render JSON fatal: %v\n", err)
			return errs.ExitInternal
		}
		return code
	}
	writeFatalText(stderr, err, debug)
	return code
}

func fatalExitCode(err error) int {
	if e, ok := errs.As(err); ok {
		return errs.ExitCodeForKind(e.Kind)
	}
	return errs.ExitInternal
}

// writeFatalText writes the message on one line. It can hold text a peer sent (the Error
// Details of a BACnet/SC hub, a name in a certificate), so it is escaped for the terminal;
// the JSON error object keeps it as it is.
func writeFatalText(w io.Writer, err error, debug bool) {
	info := errorInfoFromErr(err)
	_, _ = fmt.Fprintf(w, "error: %s\n", stderrLine(info.Kind, info.Message))
	if debug {
		writeCauseChain(w, err)
	}
}

func writeFatalJSON(stdout, stderr io.Writer, err error, debug bool) error {
	env := types.ErrorEnvelope{Error: errorInfoFromErr(err)}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if jerr := enc.Encode(env); jerr != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to encode error envelope: %v\n", jerr)
		return jerr
	}
	if _, werr := stdout.Write(buf.Bytes()); werr != nil {
		_, _ = fmt.Fprintf(stderr, "error: write stdout: %v\n", werr)
		return werr
	}
	if debug {
		writeCauseChain(stderr, err)
	}
	return nil
}

func errorInfoFromErr(err error) types.ErrorInfo {
	if e, ok := errs.As(err); ok {
		msg := e.Message
		if msg == "" && e.Cause != nil {
			msg = e.Cause.Error()
		}
		if msg == "" {
			msg = err.Error()
		}
		return types.ErrorInfo{
			Kind:    string(e.Kind),
			Code:    e.Code,
			Message: msg,
			BACnet:  e.Remote,
		}.WithPolicy(e)
	}
	return types.ErrorInfo{
		Kind:    string(errs.KindInternal),
		Code:    errs.CodeInternalUnexpected,
		Message: err.Error(),
	}
}

// writeCauseChain writes the causes of err, each on one line and escaped as the message is.
func writeCauseChain(w io.Writer, err error) {
	kind := errorInfoFromErr(err).Kind
	for c := errors.Unwrap(err); c != nil; c = errors.Unwrap(c) {
		_, _ = fmt.Fprintf(w, "cause: %s\n", stderrLine(kind, c.Error()))
	}
}

// stderrLine is msg, of an error of kind, as one line for the terminal. The lines of a
// message about the invocation (Cobra's suggestions for an unknown command, several
// malformed environment variables), which holds no text of a peer, are joined; in any other
// message a line feed is escaped like every control character.
func stderrLine(kind, msg string) string {
	if kind == string(errs.KindUsage) || kind == string(errs.KindInvalidInput) {
		var b strings.Builder
		for line := range strings.Lines(msg) {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			switch {
			case b.Len() == 0:
			case strings.HasSuffix(b.String(), "?"):
				b.WriteByte(' ')
			default:
				b.WriteString("; ")
			}
			b.WriteString(line)
		}
		msg = b.String()
	}
	return types.TerminalSafe(msg)
}
