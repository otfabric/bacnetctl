// SPDX-License-Identifier: MIT

package bac

import (
	"context"
	"errors"

	"github.com/otfabric/bacnetctl/internal/types"
	bacnet "github.com/otfabric/go-bacnet"
	"github.com/otfabric/go-bacnet/apdu"
	"github.com/otfabric/go-bacnet/bvlc"
	"github.com/otfabric/go-bacnet/server"
	"github.com/otfabric/go-bacnet/server/object"
	"github.com/otfabric/go-bacnet/service"
)

// errReadOnly refuses a confirmed service with the error go-bacnet's server uses for a
// refusal. A BVLC function is answered with its NAK (Annex J.2.1), and an unconfirmed
// service is dropped.
var errReadOnly = object.Err(bacnet.ErrorClassServices, bacnet.ErrorCodeServiceRequestDenied)

// readOnlyAuthorizer is the part of --read-only that serverHooks cannot decide, because
// go-bacnet's server has no hook before the change. It lets through what changes nothing
// and what is refused later (by a hook, or for want of a factory), and refuses everything
// else, services of a later go-bacnet included.
func readOnlyAuthorizer(q *recordQueue) server.Authorizer {
	return func(_ context.Context, r server.Request) error {
		rec, err := readOnlyDecision(r)
		if rec != nil {
			rec.Status = types.ServerRefused
			q.push(rec)
		}
		return err
	}
}

// readOnlyDecision returns the error that refuses r, nil to let it through, and the record
// of a request that changes the device when no hook makes it.
func readOnlyDecision(r server.Request) (*types.ServerRecord, error) {
	switch r.Kind {
	case server.RequestConfirmed:
		return readOnlyConfirmed(r)
	case server.RequestUnconfirmed:
		switch r.Service {
		case apdu.ServiceWhoIs, apdu.ServiceWhoHas,
			apdu.ServiceIAm: // where the recipients of event notifications are
			return nil, nil
		case apdu.ServiceTimeSynchronization, apdu.ServiceUTCTimeSynchronization: // the TimeSync hook
			return nil, nil
		}
	case server.RequestBVLC:
		switch r.Function {
		case bvlc.FunctionRegisterForeignDevice:
			// Bounded, and ends with its time-to-live, as a COV subscription does;
			// --no-foreign-devices refuses it.
			return nil, nil
		case bvlc.FunctionDeleteForeignDeviceTableEntry:
			return &types.ServerRecord{Event: types.ServerFDDelete, Address: r.Requester.Via.String()}, errReadOnly
		case bvlc.FunctionWriteBroadcastDistributionTable:
			return &types.ServerRecord{Event: types.ServerBDTWrite, Address: r.Requester.Via.String()}, errReadOnly
		case bvlc.FunctionReadBroadcastDistributionTable, bvlc.FunctionReadForeignDeviceTable,
			bvlc.FunctionDistributeBroadcastToNetwork, bvlc.FunctionOriginalBroadcastNPDU, bvlc.FunctionForwardedNPDU:
			return nil, nil
		default:
			// Not a function a BBMD acts on: refused below.
		}
	case server.RequestNetwork, server.RequestRoute:
		return nil, nil // the routes to answer over
	}
	return nil, errReadOnly
}

func readOnlyConfirmed(r server.Request) (*types.ServerRecord, error) {
	limits := bacnet.DefaultDecodeLimits()
	switch r.Service {
	case apdu.ServiceReadProperty, apdu.ServiceReadPropertyMultiple, apdu.ServiceReadRange, apdu.ServiceAtomicReadFile,
		apdu.ServiceGetAlarmSummary, apdu.ServiceGetEnrollmentSummary, apdu.ServiceGetEventInformation:
		return nil, nil
	case apdu.ServiceSubscribeCOV, apdu.ServiceSubscribeCOVProperty, apdu.ServiceSubscribeCOVPropertyMultiple:
		return nil, nil // reads by notification, and ends with its lifetime
	case apdu.ServiceWriteProperty, apdu.ServiceWritePropertyMultiple, apdu.ServiceAtomicWriteFile,
		apdu.ServiceAddListElement, apdu.ServiceRemoveListElement: // the BeforeWrite hook
		return nil, nil
	case apdu.ServiceDeleteObject, apdu.ServiceReinitializeDevice: // hooks of their own
		return nil, nil
	case apdu.ServiceCreateObject:
		// The device has no factory (DeviceFile.build), so the server refuses the request
		// itself, with the error that fits it; no hook makes the record.
		req, err := service.DecodeCreateObject(r.Payload, limits)
		if err != nil {
			return nil, rejection(err)
		}
		// Without an instance the server would choose one.
		id := bacnet.ObjectIdentifier{Instance: bacnet.WildcardInstance}
		if req.ObjectIdentifier != nil {
			id = *req.ObjectIdentifier
		} else if req.ObjectType != nil {
			id.Type = *req.ObjectType
		}
		o := objRef(id)
		return &types.ServerRecord{Event: types.ServerCreate, ObjectRef: &o}, nil
	case apdu.ServiceAcknowledgeAlarm:
		req, err := service.DecodeAcknowledgeAlarm(r.Payload, limits)
		if err != nil {
			return nil, rejection(err)
		}
		o := objRef(req.EventObject)
		return &types.ServerRecord{Event: types.ServerAcknowledge, ObjectRef: &o, State: eventStateName(req.EventStateAcked)}, errReadOnly
	case apdu.ServiceDeviceCommunicationControl:
		req, err := service.DecodeDeviceCommunicationControl(r.Payload, limits)
		if err != nil {
			return nil, rejection(err)
		}
		return &types.ServerRecord{Event: types.ServerCommControl, State: stateName(commStates, uint8(req.EnableDisable))}, errReadOnly
	}
	return nil, errReadOnly
}

// rejection is the Reject of a request that does not decode, with the reason go-bacnet's
// server gives one.
func rejection(err error) error {
	reason := uint8(bacnet.RejectReasonInvalidTag)
	switch {
	case errors.Is(err, bacnet.ErrLimitExceeded):
		reason = bacnet.RejectReasonBufferOverflow
	case errors.Is(err, bacnet.ErrTrailingData):
		reason = bacnet.RejectReasonTooManyArguments
	case errors.Is(err, service.ErrUndefinedEnumeration):
		reason = bacnet.RejectReasonUndefinedEnumeration
	}
	return &bacnet.RejectError{Reason: reason}
}
