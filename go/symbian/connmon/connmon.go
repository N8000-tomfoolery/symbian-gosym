// Package connmon reads the phone's Connection Monitor server: the open connections (packet data, WLAN, CSD) and
// events when a connection starts or ends, changes status or bearer, and when the cellular network status,
// registration or signal strength changes.
//
//	m, err := connmon.Open()
//	m.Watch()
//	for {
//		ev, err := m.Next(time.Time{})
//		fmt.Println(ev) // "connection 3 created", "connection 3 status 7000 (link layer open)", ...
//	}
//
// No capability is needed for events, the connection list and reading attributes [the server's policy in the
// Symbian^3 source; inferred the same on 9.4]. One monitor per process. Native backend; in other builds the calls
// fail with KErrNotSupported.
package connmon

import (
	"encoding/binary"
	"fmt"
	"sync"
	"time"
	"unicode/utf16"

	"gosym/symbian/internal/sys"
)

// EventType is a TConnMonEvent.
type EventType int

const (
	CreateConnection          EventType = 1
	DeleteConnection          EventType = 2 // Down, Up: bytes moved; Value 1: authoritative delete
	CreateSubConnection       EventType = 3
	DeleteSubConnection       EventType = 4
	DownlinkDataThreshold     EventType = 5
	UplinkDataThreshold       EventType = 6
	NetworkStatusChange       EventType = 7  // Value: NetworkStatus
	ConnectionStatusChange    EventType = 8  // Value: progress (nifvar.h), see Progress
	ConnectionActivityChange  EventType = 9  // Value 1: active
	NetworkRegistrationChange EventType = 10 // Value: Registration
	BearerChange              EventType = 11 // Value: Bearer
	SignalStrengthChange      EventType = 12 // Value: dBm
	BearerAvailabilityChange  EventType = 13 // Value 1: available
	IapAvailabilityChange     EventType = 14
	TransmitPowerChange       EventType = 15 // Value: mW
	SNAPsAvailabilityChange   EventType = 16
	NewWLANNetworkDetected    EventType = 17
	OldWLANNetworkLost        EventType = 18
	PacketDataAvailable       EventType = 19
	PacketDataUnavailable     EventType = 20
	BearerInfoChange          EventType = 21 // Value: BearerInfo
	BearerGroupChange         EventType = 22 // Value: bearer group mask; Extra 1: internal
)

var eventNames = map[EventType]string{
	CreateConnection: "created", DeleteConnection: "deleted", CreateSubConnection: "subconnection created",
	DeleteSubConnection: "subconnection deleted", DownlinkDataThreshold: "downlink threshold",
	UplinkDataThreshold: "uplink threshold", NetworkStatusChange: "network status",
	ConnectionStatusChange: "status", ConnectionActivityChange: "activity",
	NetworkRegistrationChange: "network registration", BearerChange: "bearer", SignalStrengthChange: "signal",
	BearerAvailabilityChange: "bearer availability", IapAvailabilityChange: "access point availability",
	TransmitPowerChange: "transmit power", SNAPsAvailabilityChange: "destination availability",
	NewWLANNetworkDetected: "new WLAN network", OldWLANNetworkLost: "WLAN network lost",
	PacketDataAvailable: "packet data available", PacketDataUnavailable: "packet data unavailable",
	BearerInfoChange: "bearer info", BearerGroupChange: "bearer group",
}

func (t EventType) String() string {
	if s, ok := eventNames[t]; ok {
		return s
	}
	return fmt.Sprintf("event %d", int(t))
}

// Event is one Connection Monitor event. Fields that the event type does not use are 0.
type Event struct {
	Time  time.Time // when the program took it from the queue
	Type  EventType
	Conn  uint32 // connection id (0: not about one connection, for example network events)
	Sub   uint32 // subconnection id
	Value int    // see the EventType constants
	Down  uint32 // bytes received
	Up    uint32 // bytes sent
	Extra int
}

// String gives one log line.
func (e Event) String() string {
	var who string
	if e.Conn != 0 {
		who = fmt.Sprintf("connection %d ", e.Conn)
		if e.Sub != 0 {
			who += fmt.Sprintf("sub %d ", e.Sub)
		}
	}
	switch e.Type {
	case CreateConnection, CreateSubConnection, PacketDataAvailable, PacketDataUnavailable:
		return who + e.Type.String()
	case DeleteConnection, DeleteSubConnection:
		return fmt.Sprintf("%s%s (down %d, up %d bytes)", who, e.Type, e.Down, e.Up)
	case ConnectionStatusChange:
		return fmt.Sprintf("%s%s %d (%s)", who, e.Type, e.Value, Progress(e.Value))
	case NetworkStatusChange:
		return fmt.Sprintf("%s%s %s", who, e.Type, NetworkStatus(e.Value))
	case NetworkRegistrationChange:
		return fmt.Sprintf("%s%s %s", who, e.Type, Registration(e.Value))
	case BearerChange:
		return fmt.Sprintf("%s%s %s", who, e.Type, Bearer(e.Value))
	case BearerInfoChange:
		return fmt.Sprintf("%s%s %s", who, e.Type, BearerInfo(e.Value))
	case SignalStrengthChange:
		return fmt.Sprintf("%s%s %d dBm", who, e.Type, e.Value)
	case DownlinkDataThreshold:
		return fmt.Sprintf("%s%s %d bytes", who, e.Type, e.Down)
	case UplinkDataThreshold:
		return fmt.Sprintf("%s%s %d bytes", who, e.Type, e.Up)
	case BearerGroupChange:
		return fmt.Sprintf("%s%s 0x%x", who, e.Type, uint32(e.Value))
	}
	return fmt.Sprintf("%s%s %d", who, e.Type, e.Value)
}

// Attributes (rconnmon.h). Pass 0 as the subconnection for the connection itself.
const (
	AttrBearer              = 1   // int, Bearer
	AttrNetworkStatus       = 2   // int, NetworkStatus
	AttrConnectionStatus    = 3   // int, progress (nifvar.h)
	AttrProtocolType        = 4   // int
	AttrNetworkRegistration = 5   // int, Registration
	AttrSignalStrength      = 6   // int, dBm
	AttrNetworkMode         = 7   // int (WLAN)
	AttrSecurityMode        = 8   // int (WLAN)
	AttrBearerInfo          = 9   // int, BearerInfo
	AttrDownlinkData        = 100 // uint, bytes
	AttrUplinkData          = 101 // uint, bytes
	AttrIAPId               = 102 // uint, access point id
	AttrNetworkIdentifier   = 103 // uint
	AttrTransmitPower       = 104 // uint, mW

	// Thresholds (SetUint): events that the server sends only when switched on.
	AttrActivityTimeThreshold       = 150 // seconds (minimum 5): ConnectionActivityChange
	AttrDownlinkDataThreshold       = 151 // bytes (minimum 4096): DownlinkDataThreshold
	AttrUplinkDataThreshold         = 152 // bytes (minimum 4096): UplinkDataThreshold
	AttrBearerAvailabilityThreshold = 153 // 1: BearerAvailabilityChange on
	AttrSignalStrengthThreshold     = 154 // 1: SignalStrengthChange on
	AttrBearerGroupThreshold        = 155 // 1: BearerGroupChange on
	AttrConnectionActive            = 200 // bool
	AttrBearerAvailability          = 201 // bool
	AttrPacketDataAvailable         = 202 // bool
	AttrIAPName                     = 300 // string, access point name in CommsDat
	AttrAccessPointName             = 301 // string, GPRS APN
	AttrTelNumber                   = 302 // string, CSD number
	AttrNetworkName                 = 303 // string, WLAN SSID
	AttrStartTime                   = 400 // package: TTime
	AttrClientInfo                  = 401 // package: TConnMonClientEnum
)

// The server's "all connections" id, for network-wide attributes (KBearerIdGPRS, ...).
const (
	BearerIdAll   = 0
	BearerIdGPRS  = 2000000
	BearerIdWCDMA = 2000001
	BearerIdCSD   = 2000002
	BearerIdGSM   = 2000003
	BearerIdWLAN  = 2000004
)

// Monitor is a session with the Connection Monitor server.
type Monitor struct {
	mu  sync.Mutex // one attribute request at a time
	buf []byte
}

// Open connects to the server.
func Open() (*Monitor, error) {
	if r := sys.CmOpen(); r < 0 {
		return nil, sys.Err("connmon open", r)
	}
	return &Monitor{buf: make([]byte, 256)}, nil
}

// Watch starts the events. Without it Next only waits.
func (m *Monitor) Watch() error { return sys.Err("connmon watch", sys.CmWatch()) }

// Next returns the next event, waiting until deadline (zero: no deadline).
func (m *Monitor) Next(deadline time.Time) (Event, error) {
	var w [7]uint32
	_, err := sys.AwaitPoll(func() int {
		if sys.CmNext(&w) {
			return 0
		}
		return sys.Pending
	}, deadline)
	if err != nil {
		return Event{}, err
	}
	return Event{Time: time.Now(), Type: EventType(w[0]), Conn: w[1], Sub: w[2], Value: int(int32(w[3])),
		Down: w[4], Up: w[5], Extra: int(int32(w[6]))}, nil
}

// Dropped is the number of events lost because the queue (64 events) was full.
func (m *Monitor) Dropped() uint32 { return sys.CmDropped() }

func (m *Monitor) request(op string, id int) (int, int, error) {
	if id < 0 {
		return 0, 0, sys.Err(op, id)
	}
	res, _ := sys.Await(id, time.Time{})
	v, n := sys.CmTake(m.buf)
	sys.ReqRelease(id)
	if res < 0 {
		return 0, 0, sys.Err(op, res)
	}
	return v, n, nil
}

// Connection is one open connection.
type Connection struct {
	ID   uint32
	Subs uint32 // subconnection count
}

// Connections lists the open connections.
func (m *Monitor) Connections() ([]Connection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count, _, err := m.request("connmon count", sys.CmCount())
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, count)
	for i := 1; i <= count; i++ {
		id, subs, r := sys.CmInfo(uint32(i))
		if r < 0 {
			return out, sys.Err("connmon info", r)
		}
		out = append(out, Connection{ID: id, Subs: subs})
	}
	return out, nil
}

// Int reads an int attribute.
func (m *Monitor) Int(conn, sub, attr uint32) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, _, err := m.request("connmon int attribute", sys.CmGet(0, conn, sub, attr))
	return v, err
}

// Uint reads an unsigned attribute.
func (m *Monitor) Uint(conn, sub, attr uint32) (uint32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, _, err := m.request("connmon uint attribute", sys.CmGet(1, conn, sub, attr))
	return uint32(v), err
}

// Bool reads a boolean attribute.
func (m *Monitor) Bool(conn, sub, attr uint32) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, _, err := m.request("connmon bool attribute", sys.CmGet(2, conn, sub, attr))
	return v != 0, err
}

// String reads a string attribute (at most 64 characters).
func (m *Monitor) String(conn, sub, attr uint32) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, n, err := m.request("connmon string attribute", sys.CmGet(3, conn, sub, attr))
	if err != nil {
		return "", err
	}
	u := make([]uint16, n/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(m.buf[2*i:])
	}
	return string(utf16.Decode(u)), nil
}

// SetUint sets an unsigned attribute, for example a threshold that switches events on:
// m.SetUint(connmon.BearerIdAll, 0, connmon.AttrSignalStrengthThreshold, 1).
func (m *Monitor) SetUint(conn, sub, attr, v uint32) error {
	return sys.Err("connmon set attribute", sys.CmSetUint(conn, sub, attr, v))
}

// Package reads a package attribute as raw bytes.
func (m *Monitor) Package(conn, sub, attr uint32) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, n, err := m.request("connmon package attribute", sys.CmGet(4, conn, sub, attr))
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), m.buf[:n]...), nil
}

// Info is a summary of one connection. Fields that could not be read stay zero; Err holds the first error.
type Info struct {
	ID       uint32
	IAP      uint32 // access point id
	IAPName  string
	APN      string // packet data only
	Bearer   Bearer
	Status   int // progress (nifvar.h)
	Down, Up uint32
	Started  time.Time
	Clients  []uint32 // UIDs of the processes that use it (at most 10)
	Err      error
}

// Info reads the usual attributes of a connection.
func (m *Monitor) Info(conn uint32) Info {
	in := Info{ID: conn}
	keep := func(err error) {
		if err != nil && in.Err == nil {
			in.Err = err
		}
	}
	var err error
	in.IAP, err = m.Uint(conn, 0, AttrIAPId)
	keep(err)
	in.IAPName, err = m.String(conn, 0, AttrIAPName)
	keep(err)
	var b int
	b, err = m.Int(conn, 0, AttrBearer)
	in.Bearer = Bearer(b)
	keep(err)
	if in.Bearer.Packet() {
		in.APN, err = m.String(conn, 0, AttrAccessPointName)
		keep(err)
	}
	in.Status, err = m.Int(conn, 0, AttrConnectionStatus)
	keep(err)
	in.Down, err = m.Uint(conn, 0, AttrDownlinkData)
	keep(err)
	in.Up, err = m.Uint(conn, 0, AttrUplinkData)
	keep(err)
	if p, err := m.Package(conn, 0, AttrStartTime); err == nil && len(p) >= 8 {
		in.Started = SymbianTime(int64(binary.LittleEndian.Uint64(p)))
	} else {
		keep(err)
	}
	if p, err := m.Package(conn, 0, AttrClientInfo); err == nil && len(p) >= 4 {
		n := int(binary.LittleEndian.Uint32(p))
		for i := 0; i < n && 4+4*i+4 <= len(p); i++ {
			in.Clients = append(in.Clients, binary.LittleEndian.Uint32(p[4+4*i:]))
		}
	} else {
		keep(err)
	}
	return in
}

// SymbianTime converts a TTime to a time.Time. TTime 0x00dcddb30f2f8000 is 1970-01-01 00:00 (Symbian's own Unix epoch
// constant; its year 0 base makes it 378 days more than a count from 0001-01-01). The value is taken as it is:
// whether the server gives local time or UTC is not checked.
func SymbianTime(us int64) time.Time {
	const unixEpoch = 0x00dcddb30f2f8000
	return time.UnixMicro(us - unixEpoch).UTC()
}

// Close cancels the events and closes the session.
func (m *Monitor) Close() error {
	sys.CmClose()
	return nil
}

// Bearer is a TConnMonBearerType.
type Bearer int

var bearerNames = map[Bearer]string{0: "unknown", 1: "CSD", 2: "WCDMA", 3: "LAN", 4: "CDMA2000", 5: "GPRS",
	6: "HSCSD", 7: "EDGE", 8: "WLAN", 9: "Bluetooth", 10: "virtual", 11: "VPN", 12: "WCDMA CSD",
	30: "external CSD", 31: "external WCDMA", 32: "external LAN", 33: "external CDMA2000", 34: "external GPRS",
	35: "external HSCSD", 36: "external EDGE", 37: "external WLAN", 38: "external Bluetooth",
	39: "external WCDMA CSD"}

func (b Bearer) String() string {
	if s, ok := bearerNames[b]; ok {
		return s
	}
	return fmt.Sprintf("bearer %d", int(b))
}

// Packet reports a packet data bearer (GPRS, EDGE, WCDMA; also the external ones).
func (b Bearer) Packet() bool {
	switch b {
	case 2, 5, 7, 31, 34, 36:
		return true
	}
	return false
}

// BearerInfo is a TConnMonBearerInfo.
type BearerInfo int

var bearerInfoNames = []string{"unknown", "CSD", "WCDMA", "LAN", "CDMA2000", "GPRS", "HSCSD", "EDGE", "WLAN",
	"Bluetooth", "virtual", "VPN", "WCDMA CSD", "HSDPA", "HSUPA", "HSxPA"}

func (b BearerInfo) String() string {
	if b >= 0 && int(b) < len(bearerInfoNames) {
		return bearerInfoNames[b]
	}
	return fmt.Sprintf("bearer info %d", int(b))
}

// NetworkStatus is a TConnMonNetworkStatus (packet data attach state).
type NetworkStatus int

func (s NetworkStatus) String() string {
	switch s {
	case 0:
		return "not available"
	case 1:
		return "unattached"
	case 2:
		return "attached"
	case 3:
		return "active"
	case 4:
		return "suspended"
	}
	return fmt.Sprintf("network status %d", int(s))
}

// Registration is a TConnMonNetworkRegistration.
type Registration int

var registrationNames = []string{"not available", "unknown", "no service", "emergency only", "searching", "busy",
	"home network", "denied", "roaming"}

func (r Registration) String() string {
	if r >= 0 && int(r) < len(registrationNames) {
		return registrationNames[r]
	}
	return fmt.Sprintf("registration %d", int(r))
}

// Progress names a connection status (the progress constants of nifvar.h).
func Progress(v int) string {
	switch v {
	case 0:
		return "uninitialised"
	case 1000:
		return "starting selection"
	case 2000:
		return "finished selection"
	case 2001:
		return "connection failure"
	case 2750:
		return "packet data configured"
	case 3000:
		return "starting connection"
	case 3350:
		return "incoming connection"
	case 3500:
		return "connection open"
	case 4000:
		return "data transfer blocked"
	case 4500:
		return "connection closed"
	case 7000:
		return "link layer open"
	case 8000:
		return "link layer closed"
	}
	switch {
	case v >= 8100 && v <= 8900:
		return "config daemon"
	case v >= 2500 && v < 5500:
		return "agent progress"
	case v >= 6000 && v < 9000:
		return "interface progress"
	}
	return "progress"
}
