package hwrm

import (
	"time"

	"gosym/symbian/internal/sys"
	"gosym/symbian/property"
)

// HWRM's power state (hwrmpowerstatesdkpskeys.h): three Publish & Subscribe keys in category KPSUidHWRMPowerState
// that the phone keeps up to date. Readable by every program (no capability).
const (
	PowerStateCategory = 0x10205041 // KPSUidHWRMPowerState
	KeyBatteryLevel    = 1          // KHWRMBatteryLevel: BatteryLevel
	KeyBatteryStatus   = 2          // KHWRMBatteryStatus: BatteryStatus
	KeyChargingStatus  = 3          // KHWRMChargingStatus: ChargingStatus
)

// BatteryLevel is EPSHWRMBatteryLevel: the bars of the battery indicator, 0 (lowest) to 7 (highest), or
// BatteryLevelUnknown.
type BatteryLevel int

const (
	BatteryLevelUnknown BatteryLevel = -1
	BatteryLevelMax     BatteryLevel = 7
)

// Percent is an approximation of the level in percent (0, 14, 29 ... 100), or -1 when it is unknown. The phone
// publishes only the 8 steps.
func (l BatteryLevel) Percent() int {
	if l < 0 || l > BatteryLevelMax {
		return -1
	}
	return int(l) * 100 / int(BatteryLevelMax)
}

// BatteryStatus is EPSHWRMBatteryStatus.
type BatteryStatus int

const (
	BatteryStatusUnknown BatteryStatus = -1
	BatteryStatusOk      BatteryStatus = 0 // also while charging
	BatteryStatusLow     BatteryStatus = 1 // the phone shows "Battery low"
	BatteryStatusEmpty   BatteryStatus = 2 // the phone shows "Recharge battery"
)

func (s BatteryStatus) String() string {
	switch s {
	case BatteryStatusOk:
		return "ok"
	case BatteryStatusLow:
		return "low"
	case BatteryStatusEmpty:
		return "empty"
	}
	return "unknown"
}

// ChargingStatus is EPSHWRMChargingStatus.
type ChargingStatus int

const (
	ChargingStatusError             ChargingStatus = -1
	ChargingStatusNotConnected      ChargingStatus = 0
	ChargingStatusCharging          ChargingStatus = 1
	ChargingStatusNotCharging       ChargingStatus = 2 // charger connected, not charging
	ChargingStatusAlmostComplete    ChargingStatus = 3
	ChargingStatusChargingComplete  ChargingStatus = 4
	ChargingStatusChargingContinued ChargingStatus = 5 // after a brief interruption
)

func (s ChargingStatus) String() string {
	switch s {
	case ChargingStatusNotConnected:
		return "not connected"
	case ChargingStatusCharging:
		return "charging"
	case ChargingStatusNotCharging:
		return "connected, not charging"
	case ChargingStatusAlmostComplete:
		return "almost complete"
	case ChargingStatusChargingComplete:
		return "complete"
	case ChargingStatusChargingContinued:
		return "charging (continued)"
	}
	return "error"
}

// Connected is true when a charger is connected (whatever the charging state).
func (s ChargingStatus) Connected() bool { return s > ChargingStatusNotConnected }

// Charging is true while the battery charges.
func (s ChargingStatus) Charging() bool {
	return s == ChargingStatusCharging || s == ChargingStatusAlmostComplete || s == ChargingStatusChargingContinued
}

// PowerState is the three keys together.
type PowerState struct {
	BatteryLevel   BatteryLevel
	BatteryStatus  BatteryStatus
	ChargingStatus ChargingStatus
}

// ReadPowerState reads the three keys. A key that the phone has not published (or that cannot be read) gives its
// unknown or error value, and the first error.
func ReadPowerState() (PowerState, error) {
	var first error
	get := func(key uint32) int {
		v, err := property.GetInt(PowerStateCategory, key)
		if err != nil {
			if first == nil {
				first = err
			}
			return -1
		}
		return v
	}
	return PowerState{
		BatteryLevel:   BatteryLevel(get(KeyBatteryLevel)),
		BatteryStatus:  BatteryStatus(get(KeyBatteryStatus)),
		ChargingStatus: ChargingStatus(get(KeyChargingStatus)),
	}, first
}

// PowerWatcher waits for changes of the power state.
type PowerWatcher struct {
	h    [3]int // property handles (sys.PropAttach)
	req  [3]int // outstanding subscriptions, -1 = none
	last PowerState
}

var powerKeys = [3]uint32{KeyBatteryLevel, KeyBatteryStatus, KeyChargingStatus}

// WatchPowerState starts watching the three keys.
func WatchPowerState() (*PowerWatcher, error) {
	pw := &PowerWatcher{h: [3]int{-1, -1, -1}, req: [3]int{-1, -1, -1}}
	pw.last, _ = ReadPowerState()
	for i, key := range powerKeys {
		h := sys.PropAttach(PowerStateCategory, key)
		if h < 0 {
			pw.Close()
			return nil, sys.Err("watch power state", h)
		}
		pw.h[i] = h
	}
	return pw, nil
}

// Next waits until the power state differs from the last one it returned (at the start: the state when the watch
// began), or the deadline (zero: none), and returns it. The phone sets the keys one by one, and sometimes to the value
// they have: such steps are skipped. Changes between two calls are not lost: the subscriptions stay.
func (pw *PowerWatcher) Next(deadline time.Time) (PowerState, error) {
	for {
		ps, err := pw.next(deadline)
		if err != nil || ps != pw.last {
			if err == nil {
				pw.last = ps
			}
			return ps, err
		}
	}
}

func (pw *PowerWatcher) next(deadline time.Time) (PowerState, error) {
	for i := range pw.req {
		if pw.req[i] < 0 {
			r := sys.PropSubscribe(pw.h[i])
			if r < 0 {
				return PowerState{}, sys.Err("subscribe power state", r)
			}
			pw.req[i] = r
		}
	}
	_, err := sys.AwaitPoll(func() int {
		for _, id := range pw.req {
			if r := sys.ReqPoll(id); r != sys.Pending {
				return r
			}
		}
		return sys.Pending
	}, deadline)
	if err != nil {
		return PowerState{}, err // the subscriptions stay for the next call
	}
	for i, id := range pw.req {
		if sys.ReqPoll(id) != sys.Pending {
			sys.ReqRelease(id)
			pw.req[i] = -1
		}
	}
	return ReadPowerState()
}

// Close ends the watch.
func (pw *PowerWatcher) Close() {
	for i := range pw.req {
		if pw.req[i] >= 0 {
			sys.ReqCancel(pw.req[i])
			sys.Await(pw.req[i], time.Time{})
			sys.ReqRelease(pw.req[i])
			pw.req[i] = -1
		}
		if pw.h[i] >= 0 {
			sys.PropClose(pw.h[i])
			pw.h[i] = -1
		}
	}
}
