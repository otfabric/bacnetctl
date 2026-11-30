// SPDX-License-Identifier: MIT

package errs

import (
	"errors"
	"fmt"
)

// Error is a typed CLI or BACnet failure with stable Kind and Code.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	Cause   error
	// Remote is what the device answered, when the failure is its Error, Reject or Abort.
	Remote *Remote
	// Policy is the request the allow-list refused (KindPolicyDenied).
	Policy *Policy
}

// Policy is a request the allow-list refused: its service and where it was
// for.
type Policy struct {
	// Operation is the name of the service ("read-property"), or
	// "confirmed-service-N" / "unconfirmed-service-N" for a choice without one.
	Operation string `json:"-"`
	// Service is the service choice and its kind.
	Service PolicyService `json:"-"`
	// Target is where the request was for; nil when the refusal reported
	// none.
	Target *PolicyTarget `json:"-"`
}

// PolicyService is the service of a refused request.
type PolicyService struct {
	Choice    uint8 `json:"choice"`
	Confirmed bool  `json:"confirmed"`
}

// PolicyTarget is where a refused request was for: the B/IP address of the
// datagram (the device, its router, or a broadcast address), the BACnet
// network and MAC of a device behind a router, and whether it was a
// broadcast.
type PolicyTarget struct {
	Address   string  `json:"address,omitempty"`
	Network   *uint16 `json:"network,omitempty"`
	MAC       string  `json:"mac,omitempty"`
	Broadcast bool    `json:"broadcast,omitempty"`
}

// Remote is the refusal of a device: a BACnet Error (class and code), a Reject or an
// Abort (reason), by name and by number.
type Remote struct {
	// PDU is "error", "reject" or "abort".
	PDU      string  `json:"pdu"`
	Class    string  `json:"class,omitempty"`
	ClassID  *uint16 `json:"class_id,omitempty"`
	Code     string  `json:"code,omitempty"`
	CodeID   *uint16 `json:"code_id,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	ReasonID *uint8  `json:"reason_id,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Kind)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// New constructs a typed error with a user-facing message.
func New(kind Kind, code, message string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

// InvalidInput wraps validation or bad user input.
func InvalidInput(code, message string, cause error) *Error {
	return New(KindInvalidInput, code, message, cause)
}

// Output wraps encode/render/write failures.
func Output(code string, cause error) *Error {
	msg := "output error"
	if cause != nil {
		msg = cause.Error()
	}
	return New(KindOutput, code, msg, cause)
}

// Internal wraps unexpected failures.
func Internal(cause error) *Error {
	return New(KindInternal, CodeInternalUnexpected, "internal error", cause)
}

// As returns (*Error, true) if err unwraps to *Error.
func As(err error) (*Error, bool) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e, true
	}
	return nil, false
}

// FormatInvalid wraps format.Parse failures.
func FormatInvalid(cause error) *Error {
	return InvalidInput(CodeInvalidFormat, fmt.Sprintf("invalid output format: %v", cause), cause)
}

// WrapValidation wraps validate.* / config check failures as invalid input with a stable message prefix.
// If cause is already a typed *Error, it is returned as-is.
func WrapValidation(cause error) *Error {
	if cause == nil {
		return nil
	}
	if e, ok := As(cause); ok {
		return e
	}
	return InvalidInput(CodeInvalidInput, fmt.Sprintf("invalid input: %v", cause), cause)
}
