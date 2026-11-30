// SPDX-License-Identifier: MIT

package types

import "github.com/otfabric/bacnetctl/internal/errs"

// ErrorInfo is the structured error object for JSON output and embedded per-row failures.
type ErrorInfo struct {
	Kind    string `json:"kind"`
	Code    string `json:"code"`
	Message string `json:"message"`
	// BACnet is the refusal of the device, when the error is its Error, Reject or Abort.
	BACnet *errs.Remote `json:"bacnet,omitempty"`
	// Reason, Operation, Service and Target are those of a request the
	// allow-list refused (kind policy_denied); omitted otherwise.
	Reason    string              `json:"reason,omitempty"`
	Operation string              `json:"operation,omitempty"`
	Service   *errs.PolicyService `json:"service,omitempty"`
	Target    *errs.PolicyTarget  `json:"target,omitempty"`
}

// WithPolicy adds the refusal of the allow-list of e to the error object.
func (i ErrorInfo) WithPolicy(e *errs.Error) ErrorInfo {
	if p := e.Policy; p != nil {
		svc := p.Service
		i.Reason, i.Operation, i.Service, i.Target = errs.CodePolicyDenied, p.Operation, &svc, p.Target
	}
	return i
}

// ErrorEnvelope is the top-level JSON shape for fatal errors (--format json).
type ErrorEnvelope struct {
	Error ErrorInfo `json:"error"`
}
