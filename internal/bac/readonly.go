// SPDX-License-Identifier: MIT

package bac

import (
	"context"

	"github.com/otfabric/bacnetctl/internal/types"
	bacnet "github.com/otfabric/go-bacnet"
	"github.com/otfabric/go-bacnet/apdu"
	"github.com/otfabric/go-bacnet/bvlc"
	"github.com/otfabric/go-bacnet/server"
	"github.com/otfabric/go-bacnet/server/object"
	"github.com/otfabric/go-bacnet/service"
)

// errReadOnly refuses a confirmed service that has no BACnet Error of its own for it, with
// the error go-bacnet's server uses for a refusal. A BVLC function is answered with its NAK
// (Annex J.2.1), and an unconfirmed service is dropped.
var errReadOnly = object.Err(bacnet.ErrorClassServices, bacnet.ErrorCodeServiceRequestDenied)

// readOnlyAuthorizer is the part of --read-only that serverHooks cannot decide, because
// go-bacnet's server has no hook before the change. It lets through what changes nothing
// and what a hook decides, and refuses everything else, services of a later go-bacnet
// included.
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
// of a refused request.
func readOnlyDecision(r server.Request) (*types.ServerRecord, error) {
	switch r.Kind {
	case server.RequestConfirmed:
		return readOnlyConfirmed(r)
	case server.RequestUnconfirmed:
		switch r.Service {
		case apdu.ServiceWhoIs, apdu.ServiceWhoHas,
			apdu.ServiceIAm,                                                     // where the recipients of event notifications are
			apdu.ServiceTimeSynchronization, apdu.ServiceUTCTimeSynchronization: // the TimeSync hook
			return nil, nil
		}
	case server.RequestBVLC:
		switch r.Function {
		case bvlc.FunctionRegisterForeignDevice:
			return &types.ServerRecord{Event: types.ServerFDRegister}, errReadOnly
		case bvlc.FunctionDeleteForeignDeviceTableEntry:
			return &types.ServerRecord{Event: types.ServerFDDelete}, errReadOnly
		case bvlc.FunctionWriteBroadcastDistributionTable:
			return &types.ServerRecord{Event: types.ServerBDTWrite}, errReadOnly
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
		rec := &types.ServerRecord{Event: types.ServerCreate}
		if req, err := service.DecodeCreateObject(r.Payload, limits); err == nil {
			// Without an instance the server would choose one.
			id := bacnet.ObjectIdentifier{Instance: bacnet.WildcardInstance}
			if req.ObjectIdentifier != nil {
				id = *req.ObjectIdentifier
			} else if req.ObjectType != nil {
				id.Type = *req.ObjectType
			}
			o := objRef(id)
			rec.ObjectRef = &o
		}
		return rec, object.ErrNotCreatable
	case apdu.ServiceAcknowledgeAlarm:
		rec := &types.ServerRecord{Event: types.ServerAcknowledge}
		if req, err := service.DecodeAcknowledgeAlarm(r.Payload, limits); err == nil {
			o := objRef(req.EventObject)
			rec.ObjectRef, rec.State = &o, eventStateName(req.EventStateAcked)
		}
		return rec, errReadOnly
	case apdu.ServiceDeviceCommunicationControl:
		rec := &types.ServerRecord{Event: types.ServerCommControl}
		if req, err := service.DecodeDeviceCommunicationControl(r.Payload, limits); err == nil {
			rec.State = stateName(commStates, uint8(req.EnableDisable))
		}
		return rec, errReadOnly
	}
	return nil, errReadOnly
}
