// Package telephony is the ETel third-party telephony API of Symbian (CTelephony, etel3rdparty.h) in Go: the phone's
// battery, signal strength, indicators (charger, network, call), flight mode, network registration, the current
// network and the phone's identity, each as a call and as a notification of the next change.
//
// The names follow CTelephony: GetBatteryInfo is BatteryInfo, NotifyChange(EBatteryInfoChange) is
// NotifyBatteryInfo, CTelephony::TBatteryInfoV1 is BatteryInfo, and so on. Only the read side is here (no calls,
// no supplementary services).
//
// Capabilities (from CTelephony's documentation): none, except SubscriberID and NetworkInfo / NotifyNetworkInfo,
// which need ReadDeviceData (not grantable to a self-signed program).
//
// Native backend (runtime/telglue.cpp); in other builds every call fails with KErrNotSupported. A call waits for
// its result without blocking the program's other goroutines.
package telephony

import (
	"bytes"
	"errors"
	"os"
	"sync"
	"time"

	"gosym/symbian/internal/sys"
)

// Error is a Symbian error code.
type Error = sys.Error

// The slots of runtime/telglue.cpp (TSlotId).
const (
	slotPhoneID = iota
	slotSubscriberID
	slotFlightMode
	slotIndicator
	slotBattery
	slotSignal
	slotRegistration
	slotNetworkInfo
	slotNetworkName
	slotOperatorName
	slotNotifyFlightMode
	slotNotifyIndicator
	slotNotifyBattery
	slotNotifySignal
	slotNotifyRegistration
	slotNotifyNetworkInfo
	slots
)

// getTimeout bounds a Get call: the phone answers them from its state, normally at once.
const getTimeout = 30 * time.Second

// Telephony is the program's CTelephony.
type Telephony struct {
	mu [slots]sync.Mutex // CTelephony takes one outstanding request per operation
}

var (
	openMu sync.Mutex
	tel    *Telephony
)

// Open returns the program's Telephony (made at the first call; CTelephony::NewL).
func Open() (*Telephony, error) {
	openMu.Lock()
	defer openMu.Unlock()
	if tel != nil {
		return tel, nil
	}
	if err := sys.Err("telephony open", sys.TelOpen()); err != nil {
		return nil, err
	}
	tel = &Telephony{}
	return tel, nil
}

// result is a completed request: its numbers and strings.
type result struct {
	w    [8]int32
	strs []string
}

func (r result) str(i int) string {
	if i < len(r.strs) {
		return r.strs[i]
	}
	return ""
}

// do runs the request of slot s until it completes or the deadline (zero: none) passes; then it is cancelled.
func (t *Telephony) do(op string, s int, deadline time.Time) (result, error) {
	t.mu[s].Lock()
	defer t.mu[s].Unlock()
	id := sys.TelStart(s)
	if id < 0 {
		return result{}, sys.Err(op, id)
	}
	res, err := sys.Await(id, deadline)
	if err != nil { // deadline: cancel, then wait for the cancelled request to end
		sys.TelCancel(s)
		res, _ = sys.Await(id, time.Time{})
	}
	var r result
	buf := make([]byte, 512)
	n := sys.TelTake(s, &r.w, buf)
	sys.ReqRelease(id)
	if err != nil {
		return result{}, err
	}
	if err := sys.Err(op, res); err != nil {
		return result{}, err
	}
	if n > 0 {
		for _, b := range bytes.Split(bytes.TrimSuffix(buf[:n], []byte("\n")), []byte("\n")) {
			r.strs = append(r.strs, string(b))
		}
	}
	return r, nil
}

func (t *Telephony) get(op string, s int) (result, error) {
	r, err := t.do(op, s, time.Now().Add(getTimeout))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return r, &Error{Op: op, Code: -33}
	}
	return r, err
}

// ---- phone identity ----

// PhoneID is CTelephony::TPhoneIdV1.
type PhoneID struct {
	Manufacturer string
	Model        string
	SerialNumber string // the IMEI on a GSM phone
}

// PhoneID is CTelephony::GetPhoneId.
func (t *Telephony) PhoneID() (PhoneID, error) {
	r, err := t.get("get phone id", slotPhoneID)
	return PhoneID{r.str(0), r.str(1), r.str(2)}, err
}

// SubscriberID is CTelephony::GetSubscriberId: the IMSI of the SIM. Needs ReadDeviceData.
func (t *Telephony) SubscriberID() (string, error) {
	r, err := t.get("get subscriber id", slotSubscriberID)
	return r.str(0), err
}

// ---- flight mode ----

// FlightModeStatus is CTelephony::TFlightModeStatus.
type FlightModeStatus int

const (
	FlightModeOff FlightModeStatus = 0
	FlightModeOn  FlightModeStatus = 1
)

func (f FlightModeStatus) String() string {
	if f == FlightModeOn {
		return "on"
	}
	return "off"
}

// FlightMode is CTelephony::GetFlightMode.
func (t *Telephony) FlightMode() (FlightModeStatus, error) {
	r, err := t.get("get flight mode", slotFlightMode)
	return FlightModeStatus(r.w[0]), err
}

// NotifyFlightMode waits for the next flight mode change (NotifyChange EFlightModeChange) or the deadline (zero:
// none).
func (t *Telephony) NotifyFlightMode(deadline time.Time) (FlightModeStatus, error) {
	r, err := t.do("notify flight mode", slotNotifyFlightMode, deadline)
	return FlightModeStatus(r.w[0]), err
}

// ---- indicators ----

// Indicator bits (CTelephony::TPhoneIndicators).
const (
	IndChargerConnected = 0x1
	IndNetworkAvailable = 0x2
	IndCallInProgress   = 0x4
)

// Indicator is CTelephony::TIndicatorV1: Indicator holds the bits that are on, Capabilities the bits the phone
// reports at all.
type Indicator struct {
	Indicator    uint32
	Capabilities uint32
}

// ChargerConnected, NetworkAvailable and CallInProgress read one bit; ok is false when the phone does not report
// it.
func (i Indicator) ChargerConnected() (on, ok bool) { return i.bit(IndChargerConnected) }
func (i Indicator) NetworkAvailable() (on, ok bool) { return i.bit(IndNetworkAvailable) }
func (i Indicator) CallInProgress() (on, ok bool)   { return i.bit(IndCallInProgress) }

func (i Indicator) bit(b uint32) (bool, bool) { return i.Indicator&b != 0, i.Capabilities&b != 0 }

// Indicator is CTelephony::GetIndicator.
func (t *Telephony) Indicator() (Indicator, error) {
	r, err := t.get("get indicator", slotIndicator)
	return Indicator{uint32(r.w[0]), uint32(r.w[1])}, err
}

// NotifyIndicator waits for the next indicator change (NotifyChange EIndicatorChange).
func (t *Telephony) NotifyIndicator(deadline time.Time) (Indicator, error) {
	r, err := t.do("notify indicator", slotNotifyIndicator, deadline)
	return Indicator{uint32(r.w[0]), uint32(r.w[1])}, err
}

// ---- battery ----

// BatteryStatus is CTelephony::TBatteryStatus.
type BatteryStatus int

const (
	PowerStatusUnknown                   BatteryStatus = 0
	PoweredByBattery                     BatteryStatus = 1
	BatteryConnectedButExternallyPowered BatteryStatus = 2
	NoBatteryConnected                   BatteryStatus = 3
	PowerFault                           BatteryStatus = 4
)

func (s BatteryStatus) String() string {
	switch s {
	case PoweredByBattery:
		return "battery"
	case BatteryConnectedButExternallyPowered:
		return "external power"
	case NoBatteryConnected:
		return "no battery"
	case PowerFault:
		return "power fault"
	}
	return "unknown"
}

// BatteryInfo is CTelephony::TBatteryInfoV1.
type BatteryInfo struct {
	Status      BatteryStatus
	ChargeLevel int // percent
}

// BatteryInfo is CTelephony::GetBatteryInfo.
func (t *Telephony) BatteryInfo() (BatteryInfo, error) {
	r, err := t.get("get battery info", slotBattery)
	return BatteryInfo{BatteryStatus(r.w[0]), int(uint32(r.w[1]))}, err
}

// NotifyBatteryInfo waits for the next battery change (NotifyChange EBatteryInfoChange).
func (t *Telephony) NotifyBatteryInfo(deadline time.Time) (BatteryInfo, error) {
	r, err := t.do("notify battery info", slotNotifyBattery, deadline)
	return BatteryInfo{BatteryStatus(r.w[0]), int(uint32(r.w[1]))}, err
}

// ---- signal ----

// SignalStrength is CTelephony::TSignalStrengthV1.
type SignalStrength struct {
	Strength int // as ETel gives it: the dBm value without its sign (64 = -64 dBm on the S24 app at 5 bars); 0 unknown
	Bars     int // the number of bars the phone shows
}

// SignalStrength is CTelephony::GetSignalStrength.
func (t *Telephony) SignalStrength() (SignalStrength, error) {
	r, err := t.get("get signal strength", slotSignal)
	return SignalStrength{int(r.w[0]), int(int8(r.w[1]))}, err
}

// NotifySignalStrength waits for the next signal strength change (NotifyChange ESignalStrengthChange).
func (t *Telephony) NotifySignalStrength(deadline time.Time) (SignalStrength, error) {
	r, err := t.do("notify signal strength", slotNotifySignal, deadline)
	return SignalStrength{int(r.w[0]), int(int8(r.w[1]))}, err
}

// ---- network ----

// RegistrationStatus is CTelephony::TRegistrationStatus.
type RegistrationStatus int

const (
	RegistrationUnknown        RegistrationStatus = 0
	NotRegisteredNoService     RegistrationStatus = 1
	NotRegisteredEmergencyOnly RegistrationStatus = 2
	NotRegisteredSearching     RegistrationStatus = 3
	RegisteredBusy             RegistrationStatus = 4
	RegisteredOnHomeNetwork    RegistrationStatus = 5
	RegistrationDenied         RegistrationStatus = 6
	RegisteredRoaming          RegistrationStatus = 7
)

func (s RegistrationStatus) String() string {
	switch s {
	case NotRegisteredNoService:
		return "no service"
	case NotRegisteredEmergencyOnly:
		return "emergency only"
	case NotRegisteredSearching:
		return "searching"
	case RegisteredBusy:
		return "registered, busy"
	case RegisteredOnHomeNetwork:
		return "home network"
	case RegistrationDenied:
		return "denied"
	case RegisteredRoaming:
		return "roaming"
	}
	return "unknown"
}

// Registered is true on the home network, roaming, or busy.
func (s RegistrationStatus) Registered() bool {
	return s == RegisteredOnHomeNetwork || s == RegisteredRoaming || s == RegisteredBusy
}

// NetworkRegistration is CTelephony::GetNetworkRegistrationStatus.
func (t *Telephony) NetworkRegistration() (RegistrationStatus, error) {
	r, err := t.get("get network registration", slotRegistration)
	return RegistrationStatus(r.w[0]), err
}

// NotifyNetworkRegistration waits for the next registration change (NotifyChange
// ENetworkRegistrationStatusChange).
func (t *Telephony) NotifyNetworkRegistration(deadline time.Time) (RegistrationStatus, error) {
	r, err := t.do("notify network registration", slotNotifyRegistration, deadline)
	return RegistrationStatus(r.w[0]), err
}

// NetworkMode is CTelephony::TNetworkMode.
type NetworkMode int

const (
	NetworkModeUnknown      NetworkMode = 0
	NetworkModeUnregistered NetworkMode = 1
	NetworkModeGsm          NetworkMode = 2
	NetworkModeAmps         NetworkMode = 3
	NetworkModeCdma95       NetworkMode = 4
	NetworkModeCdma2000     NetworkMode = 5
	NetworkModeWcdma        NetworkMode = 6
)

func (m NetworkMode) String() string {
	switch m {
	case NetworkModeUnregistered:
		return "unregistered"
	case NetworkModeGsm:
		return "GSM"
	case NetworkModeAmps:
		return "AMPS"
	case NetworkModeCdma95:
		return "CDMA95"
	case NetworkModeCdma2000:
		return "CDMA2000"
	case NetworkModeWcdma:
		return "WCDMA"
	}
	return "unknown"
}

// NetworkInfo is CTelephony::TNetworkInfoV1 (without the CDMA fields).
type NetworkInfo struct {
	Mode             NetworkMode
	Status           int // TNetworkStatus: 0 unknown, 1 available, 2 current, 3 forbidden
	CountryCode      string
	NetworkID        string
	DisplayTag       string
	ShortName        string
	LongName         string
	Band             int  // TNetworkBandInfo (CDMA)
	Access           int  // TNetworkAccess: 0 unknown, 1 GSM, 2 GSM compact, 3 UTRAN
	AreaKnown        bool // LocationAreaCode and CellID are valid
	LocationAreaCode uint32
	CellID           uint32
}

func networkInfo(r result) NetworkInfo {
	return NetworkInfo{
		Mode: NetworkMode(r.w[0]), Status: int(r.w[1]), Band: int(r.w[2]), Access: int(r.w[3]), AreaKnown: r.w[4] != 0,
		LocationAreaCode: uint32(r.w[5]), CellID: uint32(r.w[6]),
		CountryCode: r.str(0), NetworkID: r.str(1), DisplayTag: r.str(2), ShortName: r.str(3), LongName: r.str(4),
	}
}

// NetworkInfo is CTelephony::GetCurrentNetworkInfo. Needs ReadDeviceData.
func (t *Telephony) NetworkInfo() (NetworkInfo, error) {
	r, err := t.get("get network info", slotNetworkInfo)
	return networkInfo(r), err
}

// NotifyNetworkInfo waits for the next change of the current network (NotifyChange ECurrentNetworkInfoChange).
// Needs ReadDeviceData.
func (t *Telephony) NotifyNetworkInfo(deadline time.Time) (NetworkInfo, error) {
	r, err := t.do("notify network info", slotNotifyNetworkInfo, deadline)
	return networkInfo(r), err
}

// NetworkName is CTelephony::GetCurrentNetworkName.
func (t *Telephony) NetworkName() (string, error) {
	r, err := t.get("get network name", slotNetworkName)
	return r.str(0), err
}

// OperatorName is CTelephony::GetOperatorName (the name from the SIM).
func (t *Telephony) OperatorName() (string, error) {
	r, err := t.get("get operator name", slotOperatorName)
	return r.str(0), err
}
