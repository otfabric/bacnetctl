// SPDX-License-Identifier: MIT

package bac

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/otfabric/bacnetctl/internal/config"
	"github.com/otfabric/bacnetctl/internal/types"
	bacnet "github.com/otfabric/go-bacnet"
	"github.com/otfabric/go-bacnet/apdu"
	"github.com/otfabric/go-bacnet/bvlc"
	"github.com/otfabric/go-bacnet/client"
	"github.com/otfabric/go-bacnet/server"
	"github.com/otfabric/go-bacnet/service"
)

// readOnlyDevice has an object for every operation a client can ask for: a value, an input
// in alarm, a list, files of both access methods and an object that can be deleted.
const readOnlyDevice = `{"device_instance": 7, "device_name": "d", "objects": [
	{"type": "device", "instance": 7, "object_name": "d"},
	{"type": "analog-input", "instance": 1, "object_name": "ai", "present_value": 100, "intrinsic_reporting":
	 {"notification_class": 1, "high_limit": 50, "low_limit": 0}},
	{"type": "analog-value", "instance": 1, "object_name": "av", "present_value": 21, "deletable": true},
	{"type": "notification-class", "instance": 1, "object_name": "nc"},
	{"type": "file", "instance": 1, "object_name": "stream", "stream_data_base64": "aGVsbG8="},
	{"type": "file", "instance": 2, "object_name": "records", "access_method": "record", "records": ["a"]}
], "object_lifecycle": {"creatable_types": ["analog-value", "binary-value"]}}`

func deviceFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "device.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// state is what a client can read of the served device: every property of every object, the
// content of the files and the active events. The clock is left out.
func state(t *testing.T, c *client.Client, target client.Target) string {
	t.Helper()
	ctx := t.Context()
	device := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeDevice, Instance: 7}
	list, err := c.ReadProperty(ctx, target, device, bacnet.PropertyReference{Identifier: bacnet.PropertyObjectList})
	if err != nil {
		t.Fatal(err)
	}
	out := fmt.Sprintf("%+v\n", list)
	for _, id := range []bacnet.ObjectIdentifier{device, {Type: 0, Instance: 1}, {Type: 2, Instance: 1}, {Type: 15, Instance: 1}, {Type: 10, Instance: 1}, {Type: 10, Instance: 2}} {
		for _, r := range must(c.ReadPropertyMultiple(ctx, target, []service.ReadAccessSpecification{{Object: id, Properties: []bacnet.PropertyReference{{Identifier: bacnet.PropertyAll}}}}))(t) {
			for _, p := range r.Properties {
				switch p.Property.Identifier {
				case bacnet.PropertyLocalTime, bacnet.PropertyLocalDate:
					continue
				default:
					out += fmt.Sprintf("%v %v %+v %v\n", id, p.Property, p.Value, p.Err)
				}
			}
		}
	}
	stream := must(c.AtomicReadFile(ctx, target, service.AtomicReadFileRequest{File: bacnet.ObjectIdentifier{Type: 10, Instance: 1}, Access: service.FileAccessStream, Count: 100}))(t)
	records := must(c.AtomicReadFile(ctx, target, service.AtomicReadFileRequest{File: bacnet.ObjectIdentifier{Type: 10, Instance: 2}, Access: service.FileAccessRecord, Count: 10}))(t)
	events := must(c.GetEventInformation(ctx, target, service.GetEventInformationRequest{}))(t)
	return out + fmt.Sprintf("%q %q %+v", stream.Data, records.Records, events)
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// awaitAlarm waits for the event of analog-input:1, which starts out of its limits.
func awaitAlarm(t *testing.T, c *client.Client, target client.Target) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if e := must(c.GetEventInformation(t.Context(), target, service.GetEventInformationRequest{}))(t); len(e.Summaries) == 1 {
			return
		}
	}
	t.Fatal("no event of analog-input:1")
}

// --read-only refuses every operation of a client that changes the device, prints each as
// refused, and leaves everything a client can read as it was.
func TestServeReadOnlyRefusesEveryChange(t *testing.T) {
	s := serve(t, config.ServerRunConfig{ReadOnly: true, DeviceFile: deviceFile(t, readOnlyDevice)}, "")
	c := testClient(t)
	awaitAlarm(t, c, s.target)
	before := state(t, c, s.target)

	av := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeAnalogValue, Instance: 1}
	ai := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeAnalogInput, Instance: 1}
	nc := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeNotificationClass, Instance: 1}
	stream := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeFile, Instance: 1}
	records := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeFile, Instance: 2}
	name := bacnet.PropertyReference{Identifier: bacnet.PropertyObjectName}
	newID := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeAnalogValue, Instance: 9}
	binaryValue := bacnet.ObjectTypeBinaryValue
	recipients := service.ListElementRequest{Object: nc, Property: bacnet.PropertyReference{Identifier: bacnet.PropertyRecipientList},
		Elements: []bacnet.Element{{Value: bacnet.RealValue(1)}}}
	date, clockTime := DateTimeOf(time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC))
	when := service.TimeStamp{Choice: service.TimeStampSequence, Sequence: 1}
	reinit := func(st service.ReinitializedStateOfDevice) func(context.Context) error {
		return func(ctx context.Context) error {
			return c.ReinitializeDevice(ctx, s.target, service.ReinitializeDeviceRequest{State: st})
		}
	}
	comm := func(st service.EnableDisable) func(context.Context) error {
		return func(ctx context.Context) error {
			return c.DeviceCommunicationControl(ctx, s.target, service.DeviceCommunicationControlRequest{EnableDisable: st})
		}
	}
	const (
		property = bacnet.ErrorClassProperty
		objects  = bacnet.ErrorClassObject
		services = bacnet.ErrorClassServices
		denied   = bacnet.ErrorCodeServiceRequestDenied
	)
	for _, tc := range []struct {
		name        string
		do          func(context.Context) error
		class, code uint16 // 0, 0 for an unconfirmed service
		event       string
		object      string
		state       string
	}{
		{"WriteProperty", func(ctx context.Context) error {
			return c.WriteProperty(ctx, s.target, av, pvRef, bacnet.RealValue(1), nil)
		}, property, bacnet.ErrorCodeWriteAccessDenied, types.ServerWrite, "analog-value:1", ""},
		{"WritePropertyMultiple", func(ctx context.Context) error {
			return c.WritePropertyMultiple(ctx, s.target, []service.WriteAccessSpecification{{Object: av, Properties: []service.WritePropertyValue{{Property: pvRef, Value: bacnet.RealValue(1)}}}})
		}, property, bacnet.ErrorCodeWriteAccessDenied, types.ServerWrite, "analog-value:1", ""},
		{"AtomicWriteFile, stream", func(ctx context.Context) error {
			_, err := c.AtomicWriteFile(ctx, s.target, service.AtomicWriteFileRequest{File: stream, Access: service.FileAccessStream, Data: []byte("x")})
			return err
		}, objects, bacnet.ErrorCodeFileAccessDenied, types.ServerWrite, "file:1", ""},
		{"AtomicWriteFile, record", func(ctx context.Context) error {
			_, err := c.AtomicWriteFile(ctx, s.target, service.AtomicWriteFileRequest{File: records, Access: service.FileAccessRecord, StartPosition: -1, Records: [][]byte{[]byte("x")}})
			return err
		}, objects, bacnet.ErrorCodeFileAccessDenied, types.ServerWrite, "file:2", ""},
		{"WriteProperty of File_Size", func(ctx context.Context) error {
			return c.WriteProperty(ctx, s.target, stream, bacnet.PropertyReference{Identifier: bacnet.PropertyFileSize}, bacnet.UnsignedValue(0), nil)
		}, property, bacnet.ErrorCodeWriteAccessDenied, types.ServerWrite, "file:1", ""},
		{"AddListElement", func(ctx context.Context) error { return c.AddListElement(ctx, s.target, recipients) },
			property, bacnet.ErrorCodeWriteAccessDenied, types.ServerWrite, "notification-class:1", ""},
		{"RemoveListElement", func(ctx context.Context) error { return c.RemoveListElement(ctx, s.target, recipients) },
			property, bacnet.ErrorCodeWriteAccessDenied, types.ServerWrite, "notification-class:1", ""},
		{"CreateObject by type", func(ctx context.Context) error {
			_, err := c.CreateObject(ctx, s.target, service.CreateObjectRequest{ObjectType: &av.Type, InitialValues: []service.PropertyValue{
				{Property: name, Value: bacnet.ApplicationValue{Kind: bacnet.ValueCharacterString, Character: bacnet.CharacterString{Value: "x"}}},
				{Property: pvRef, Value: bacnet.RealValue(42)}}})
			return err
		}, objects, bacnet.ErrorCodeDynamicCreationNotSupported, types.ServerCreate, "analog-value:4194303", ""},
		{"CreateObject by identifier", func(ctx context.Context) error {
			_, err := c.CreateObject(ctx, s.target, service.CreateObjectRequest{ObjectIdentifier: &newID})
			return err
		}, objects, bacnet.ErrorCodeDynamicCreationNotSupported, types.ServerCreate, "analog-value:9", ""},
		{"CreateObject of a type the device does not have", func(ctx context.Context) error {
			_, err := c.CreateObject(ctx, s.target, service.CreateObjectRequest{ObjectType: &binaryValue})
			return err
		}, objects, bacnet.ErrorCodeUnsupportedObjectType, types.ServerCreate, "binary-value:4194303", ""},
		{"DeleteObject", func(ctx context.Context) error {
			return c.DeleteObject(ctx, s.target, service.DeleteObjectRequest{Object: av})
		}, objects, bacnet.ErrorCodeObjectDeletionNotPermitted, types.ServerDelete, "analog-value:1", ""},
		{"AcknowledgeAlarm", func(ctx context.Context) error {
			return c.AcknowledgeAlarm(ctx, s.target, service.AcknowledgeAlarmRequest{EventObject: ai, EventStateAcked: 3, TimeStamp: when, TimeOfAcknowledgment: when})
		}, services, denied, types.ServerAcknowledge, "analog-input:1", "high-limit"},
		{"DeviceCommunicationControl enable", comm(service.EnableDisableEnable), services, denied, types.ServerCommControl, "", "enable"},
		{"DeviceCommunicationControl disable", comm(service.EnableDisableDisable), services, denied, types.ServerCommControl, "", "disable"},
		{"DeviceCommunicationControl disable-initiation", comm(service.EnableDisableDisableInitiation), services, denied, types.ServerCommControl, "", "disable-initiation"},
		{"ReinitializeDevice coldstart", reinit(service.ReinitializedColdstart), services, denied, types.ServerReinitialize, "", "coldstart"},
		{"ReinitializeDevice warmstart", reinit(service.ReinitializedWarmstart), services, denied, types.ServerReinitialize, "", "warmstart"},
		{"ReinitializeDevice activate-changes", reinit(service.ReinitializedActivateChanges), services, denied, types.ServerReinitialize, "", "activate-changes"},
		{"ReinitializeDevice start-restore", reinit(service.ReinitializedStartRestore), services, denied, types.ServerReinitialize, "", "start-restore"},
		{"TimeSynchronization", func(ctx context.Context) error {
			return c.TimeSynchronization(ctx, s.target.Endpoint, false, service.TimeSynchronization{Date: date, Time: clockTime})
		}, 0, 0, types.ServerTimeSync, "", ""},
		{"UTCTimeSynchronization", func(ctx context.Context) error {
			return c.UTCTimeSynchronization(ctx, s.target.Endpoint, false, service.TimeSynchronization{Date: date, Time: clockTime})
		}, 0, 0, types.ServerTimeSync, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			class, code := errorOf(tc.do(t.Context()))
			if class != tc.class || code != tc.code {
				t.Errorf("answer: class %d code %d, want class %d code %d", class, code, tc.class, tc.code)
			}
			select {
			case r := <-s.records:
				object := ""
				if r.ObjectRef != nil {
					object = r.Object
				}
				if r.Event != tc.event || r.Status != types.ServerRefused || object != tc.object || r.State != tc.state {
					t.Errorf("record: event %q, status %q, object %q, state %q", r.Event, r.Status, object, r.State)
				}
			case <-time.After(2 * time.Second):
				t.Error("no record")
			}
			if after := state(t, c, s.target); after != before {
				t.Errorf("the device changed:\n%s\nbefore:\n%s", after, before)
			}
		})
	}
	v, err := c.ReadProperty(t.Context(), s.target, bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeDevice, Instance: 7}, bacnet.PropertyReference{Identifier: bacnet.PropertyLocalDate})
	if err != nil || DateText(v.Date) == DateText(date) {
		t.Errorf("Local_Date after the time synchronizations: %+v %v", v, err)
	}
	// A type that is only creatable is not listed as supported: nothing can be created.
	v = must(c.ReadProperty(t.Context(), s.target, bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeDevice, Instance: 7},
		bacnet.PropertyReference{Identifier: bacnet.PropertyProtocolObjectTypesSupported}))(t)
	if b := v.BitString.Bytes[0]; b&(0x80>>2) == 0 || b&(0x80>>5) != 0 {
		t.Errorf("Protocol_Object_Types_Supported: %08b, want analog-value (2) and not binary-value (5)", b)
	}
}

// errorOf is the class and code of the BACnet Error in err, or 0, 0 without one.
func errorOf(err error) (class, code uint16) {
	if e, ok := errors.AsType[*service.WritePropertyMultipleError](err); ok {
		return e.Class, e.Code
	}
	if e, ok := errors.AsType[*bacnet.ErrorResponse](err); ok {
		return e.Class, e.Code
	}
	return 0, 0
}

// A wrong password is answered as such, with --read-only too, and the right one does not
// lift the refusal.
func TestServeReadOnlyPassword(t *testing.T) {
	s := serve(t, config.ServerRunConfig{ReadOnly: true}, "secret")
	c := testClient(t)
	for pw, want := range map[string]uint16{"wrong": bacnet.ErrorCodePasswordFailure, "secret": bacnet.ErrorCodeServiceRequestDenied} {
		text := bacnet.CharacterString{Value: pw}
		err := c.ReinitializeDevice(t.Context(), s.target, service.ReinitializeDeviceRequest{State: service.ReinitializedColdstart, Password: &text})
		if _, code := errorOf(err); code != want {
			t.Errorf("reinitialize with %q: %v", pw, err)
		}
	}
	text := bacnet.CharacterString{Value: "secret"}
	err := c.DeviceCommunicationControl(t.Context(), s.target, service.DeviceCommunicationControlRequest{EnableDisable: service.EnableDisableDisableInitiation, Password: &text})
	if _, code := errorOf(err); code != bacnet.ErrorCodeServiceRequestDenied {
		t.Errorf("comm-control: %v", err)
	}
}

// Without --read-only, DeviceCommunicationControl and AcknowledgeAlarm are carried out.
func TestServeAcknowledgeAndCommControl(t *testing.T) {
	s := serve(t, config.ServerRunConfig{DeviceFile: deviceFile(t, readOnlyDevice)}, "")
	c := testClient(t)
	if err := c.DeviceCommunicationControl(t.Context(), s.target, service.DeviceCommunicationControlRequest{EnableDisable: service.EnableDisableDisableInitiation}); err != nil {
		t.Errorf("comm-control: %v", err)
	}
	awaitAlarm(t, c, s.target)
	when := service.TimeStamp{Choice: service.TimeStampSequence, Sequence: 1}
	err := c.AcknowledgeAlarm(t.Context(), s.target, service.AcknowledgeAlarmRequest{
		EventObject: bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeAnalogInput, Instance: 1}, EventStateAcked: 3, TimeStamp: when, TimeOfAcknowledgment: when})
	if _, code := errorOf(err); code == bacnet.ErrorCodeServiceRequestDenied {
		t.Errorf("acknowledge: %v", err)
	}
}

// The state-changing services bacnetctl gives go-bacnet's server no hook for are not
// served, with --read-only or without: a confirmed request is rejected, and
// Protocol_Services_Supported lists none of them.
func TestServeServicesNotServed(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		s := serve(t, config.ServerRunConfig{ReadOnly: readOnly}, "")
		c := testClient(t)
		for name, err := range map[string]error{
			"LifeSafetyOperation":      c.LifeSafetyOperation(t.Context(), s.target, service.LifeSafetyOperationRequest{RequestingSource: "x", Request: 1}),
			"ConfirmedPrivateTransfer": c.ConfirmedPrivateTransfer(t.Context(), s.target, service.PrivateTransfer{VendorID: 1, ServiceNumber: 1}),
			"ConfirmedTextMessage":     c.ConfirmedTextMessage(t.Context(), s.target, service.TextMessage{TextMessageSourceDevice: bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeDevice, Instance: 1}, Message: "x"}),
		} {
			if rj, ok := errors.AsType[*bacnet.RejectError](err); !ok || rj.Reason != bacnet.RejectReasonUnrecognizedService {
				t.Errorf("read-only %v: %s: %v", readOnly, name, err)
			}
		}
		v := must(c.ReadProperty(t.Context(), s.target, bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeDevice, Instance: 1234},
			bacnet.PropertyReference{Identifier: bacnet.PropertyProtocolServicesSupported}))(t)
		listed := func(bit int) bool { return v.BitString.Bytes[bit/8]&(0x80>>(bit%8)) != 0 }
		// BACnetServicesSupported (clause 21): private transfer 18 and 30, text message 19
		// and 31, VT 21 to 23, life safety 37, WriteGroup 40.
		for _, bit := range []int{18, 19, 21, 22, 23, 30, 31, 37, 40} {
			if listed(bit) {
				t.Errorf("read-only %v: service bit %d is set", readOnly, bit)
			}
		}
		if !listed(15) {
			t.Error("WriteProperty is not listed: the bits are read wrongly")
		}
	}
}

// A device file holds no Schedule, so the device writes no property of its own accord.
func TestDeviceFileHoldsNoSchedule(t *testing.T) {
	df, err := ParseDeviceFile([]byte(`{"device_instance": 1, "device_name": "d", "objects": [
		{"type": "device", "instance": 1, "object_name": "d"}, {"type": "schedule", "instance": 1, "object_name": "s"}]}`))
	if err == nil {
		_, err = df.Build()
	}
	if err == nil {
		t.Error("a device file with a schedule was accepted")
	}
}

// COV subscriptions stay possible with --read-only: they read by notification.
func TestServeReadOnlyCOV(t *testing.T) {
	s := serve(t, config.ServerRunConfig{ReadOnly: true}, "")
	c := testClient(t)
	av := bacnet.ObjectIdentifier{Type: bacnet.ObjectTypeAnalogValue, Instance: 1}
	sub, err := c.SubscribeCOV(t.Context(), s.target, av, client.COVOptions{Lifetime: 60, BufferSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	for timeout, notified := time.After(10*time.Second), false; !notified; {
		select {
		case ev := <-sub.Events():
			notified = ev.Notification != nil && ev.Notification.MonitoredObject == av
		case <-timeout:
			t.Fatal("no initial notification")
		}
	}
	if err := sub.Close(); err != nil {
		t.Error(err)
	}
}

// With --read-only a BBMD accepts a foreign device, and no client deletes its registration
// or writes the BDT.
func TestServeReadOnlyBBMD(t *testing.T) {
	s := serve(t, config.ServerRunConfig{ReadOnly: true, BBMD: true, BDT: []string{"10.0.0.1"}}, "")
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	ask := func(frame []byte) []byte {
		t.Helper()
		_ = pc.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := pc.WriteTo(frame, net.UDPAddrFromAddrPort(s.target.Endpoint.Addr)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 1500)
		for {
			n, _, err := pc.ReadFrom(buf)
			if err != nil {
				t.Fatal(err)
			}
			if n >= 6 && buf[1] == 0x00 { // BVLC-Result
				return buf[4:6]
			}
		}
	}
	self := pc.LocalAddr().(*net.UDPAddr).AddrPort()
	ip := self.Addr().Unmap().As4()
	del := binary.BigEndian.AppendUint16(append([]byte{0x81, 0x08, 0x00, 0x0A}, ip[:]...), self.Port())
	// A registration is carried out without a record: the first record is that of the
	// deletion.
	if got := ask([]byte{0x81, 0x05, 0x00, 0x06, 0x00, 0x3C}); !slices.Equal(got, []byte{0, 0}) {
		t.Errorf("registration: result %x", got)
	}
	for _, tc := range []struct {
		event string
		frame []byte
		nak   []byte // Annex J.2.1
	}{
		{types.ServerFDDelete, del, []byte{0x00, 0x50}},
		{types.ServerBDTWrite, []byte{0x81, 0x01, 0x00, 0x0E, 10, 0, 0, 2, 0xBA, 0xC0, 255, 255, 255, 255}, []byte{0x00, 0x10}},
	} {
		if got := ask(tc.frame); !slices.Equal(got, tc.nak) {
			t.Errorf("%s: result %x, want %x", tc.event, got, tc.nak)
		}
		select {
		case r := <-s.records:
			if r.Event != tc.event || r.Status != types.ServerRefused || r.Address != self.String() {
				t.Errorf("%s: record %+v", tc.event, r)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s: no record", tc.event)
		}
	}
	c := testClient(t)
	if fdt := must(c.ReadForeignDeviceTable(t.Context(), s.target.Endpoint))(t); len(fdt) != 1 || fdt[0].Address.Addr != self {
		t.Errorf("FDT: %+v", fdt)
	}
	if bdt := must(c.ReadBroadcastDistributionTable(t.Context(), s.target.Endpoint))(t); len(bdt) != 2 || bdt[1].Endpoint.Addr != netip.MustParseAddrPort("10.0.0.1:47808") {
		t.Errorf("BDT: %+v", bdt)
	}
}

// The decision lets through exactly the services that change nothing or that a hook
// decides: any other choice, one of a later go-bacnet included, is refused. (A CreateObject
// that decodes is let through to a server without factories; this one is empty.)
func TestReadOnlyDecision(t *testing.T) {
	hooked := []uint8{apdu.ServiceWriteProperty, apdu.ServiceWritePropertyMultiple, apdu.ServiceAtomicWriteFile, apdu.ServiceAddListElement,
		apdu.ServiceRemoveListElement, apdu.ServiceDeleteObject, apdu.ServiceReinitializeDevice}
	reads := []uint8{apdu.ServiceReadProperty, apdu.ServiceReadPropertyMultiple, apdu.ServiceReadRange, apdu.ServiceAtomicReadFile, apdu.ServiceGetAlarmSummary,
		apdu.ServiceGetEnrollmentSummary, apdu.ServiceGetEventInformation, apdu.ServiceSubscribeCOV, apdu.ServiceSubscribeCOVProperty, apdu.ServiceSubscribeCOVPropertyMultiple}
	unconfirmed := []uint8{apdu.ServiceWhoIs, apdu.ServiceWhoHas, apdu.ServiceIAm, apdu.ServiceTimeSynchronization, apdu.ServiceUTCTimeSynchronization}
	functions := []uint8{uint8(bvlc.FunctionRegisterForeignDevice), uint8(bvlc.FunctionReadBroadcastDistributionTable), uint8(bvlc.FunctionReadForeignDeviceTable),
		uint8(bvlc.FunctionDistributeBroadcastToNetwork), uint8(bvlc.FunctionOriginalBroadcastNPDU), uint8(bvlc.FunctionForwardedNPDU)}
	for i := range 256 {
		n := uint8(i)
		for _, tc := range []struct {
			r    server.Request
			open bool
		}{
			{server.Request{Kind: server.RequestConfirmed, Service: n}, slices.Contains(hooked, n) || slices.Contains(reads, n)},
			{server.Request{Kind: server.RequestUnconfirmed, Service: n}, slices.Contains(unconfirmed, n)},
			{server.Request{Kind: server.RequestBVLC, Function: bvlc.Function(n)}, slices.Contains(functions, n)},
			{server.Request{Kind: server.RequestNetwork, Message: n}, true},
			{server.Request{Kind: 99, Service: n}, false},
		} {
			rec, err := readOnlyDecision(tc.r)
			if (err == nil) != tc.open || (err == nil && rec != nil) {
				t.Errorf("%s %d: record %+v, error %v", tc.r.Kind, n, rec, err)
			}
		}
	}
}

// A request that does not decode gets the Reject it gets without --read-only, and no
// record.
func TestServeReadOnlyMalformed(t *testing.T) {
	answers := map[bool]map[string]string{}
	for _, readOnly := range []bool{false, true} {
		s := serve(t, config.ServerRunConfig{ReadOnly: readOnly}, "")
		conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(s.target.Endpoint.Addr))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		answers[readOnly] = map[string]string{}
		// Each request has an invoke ID of its own: the server drops one with the ID of a
		// request that it has answered and not yet ended.
		var invokeID byte
		for name, tc := range map[string]struct {
			service uint8
			payload []byte
		}{
			"create, empty":               {apdu.ServiceCreateObject, nil},
			"create, wrong tag":           {apdu.ServiceCreateObject, []byte{0x21, 0x01}},
			"acknowledge, empty":          {apdu.ServiceAcknowledgeAlarm, nil},
			"acknowledge, wrong tag":      {apdu.ServiceAcknowledgeAlarm, []byte{0x21, 0x01}},
			"comm-control, empty":         {apdu.ServiceDeviceCommunicationControl, nil},
			"comm-control, undefined":     {apdu.ServiceDeviceCommunicationControl, []byte{0x19, 0x09}},
			"comm-control, trailing data": {apdu.ServiceDeviceCommunicationControl, []byte{0x19, 0x00, 0x21, 0x01}},
		} {
			frame := append([]byte{0x81, 0x0A, 0, 0, 0x01, 0x04, 0x00, 0x05, invokeID, tc.service}, tc.payload...)
			frame[3] = byte(len(frame))
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			if _, err := conn.Write(frame); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 1500)
			n, err := conn.Read(buf)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if n != 9 || buf[6]>>4 != 6 || buf[7] != invokeID {
				t.Errorf("read-only %v: %s: answer %x, want a Reject", readOnly, name, buf[:n])
			}
			answers[readOnly][name] = fmt.Sprintf("Reject, reason %d", buf[8])
			invokeID++
		}
		s.stop(t)
		if s.summary.Records != 1 {
			t.Errorf("read-only %v: %d records, want only the listening one", readOnly, s.summary.Records)
		}
	}
	if !maps.Equal(answers[false], answers[true]) {
		t.Errorf("answers %v, with --read-only %v", answers[false], answers[true])
	}
}

// A broadcast that a foreign device distributes reaches the other foreign devices, with
// --read-only too.
func TestServeReadOnlyBBMDDistributes(t *testing.T) {
	s := serve(t, config.ServerRunConfig{ReadOnly: true, BBMD: true}, "")
	var nodes [2]*net.UDPConn
	read := func(c *net.UDPConn, function byte) []byte {
		t.Helper()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		buf := make([]byte, 1500)
		for {
			n, err := c.Read(buf)
			if err != nil {
				t.Fatalf("no BVLC function %#x: %v", function, err)
			}
			if n > 4 && buf[1] == function {
				return buf[:n]
			}
		}
	}
	for i := range nodes {
		c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(s.target.Endpoint.Addr))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		nodes[i] = c
		if _, err := c.Write([]byte{0x81, 0x05, 0x00, 0x06, 0x00, 0x3C}); err != nil {
			t.Fatal(err)
		}
		read(c, 0x00)
	}
	npdu := []byte{0x01, 0x00, 0x10, 0x07, 0x3D, 0x02, 0x00, 'x'} // Who-Has of an unknown name
	if _, err := nodes[0].Write(append([]byte{0x81, 0x09, 0x00, byte(4 + len(npdu))}, npdu...)); err != nil {
		t.Fatal(err)
	}
	if got := read(nodes[1], 0x04); !slices.Equal(got[10:], npdu) {
		t.Errorf("forwarded %x, want the NPDU %x", got, npdu)
	}
}
