// Package hwrm drives the phone's vibration and lights through S60's Hardware Resource Manager. Calls return at once;
// the phone times the vibration and the light by itself. No capability.
package hwrm

import (
	"time"

	"gosym/symbian/internal/sys"
)

// MaxDuration is the longest vibration or light period one call can ask for.
const MaxDuration = time.Duration(1<<31/1000-1) * time.Millisecond

func ms(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	if d > MaxDuration {
		d = MaxDuration
	}
	return int(d / time.Millisecond)
}

// Vibrate starts the vibration for d (at least 1 ms); intensity -100..100, 0 for the phone's default. A call while
// it vibrates replaces the running vibration. With "Vibrating alert" off in the user's profile it fails with
// KErrAccessDenied (-21): HWRM does not let an application override that setting.
func Vibrate(d time.Duration, intensity int) error {
	n := ms(d)
	if n == 0 {
		n = 1
	}
	return sys.Err("hwrm vibrate", sys.VibraStart(n, intensity))
}

// StopVibra stops the vibration.
func StopVibra() error { return sys.Err("hwrm stop vibra", sys.VibraStop()) }

// VibraEnabled reports the user's profile setting "Vibrating alert".
func VibraEnabled() (bool, error) {
	r := sys.VibraEnabled()
	if err := sys.Err("hwrm vibra setting", r); err != nil {
		return false, err
	}
	return r == 1, nil
}

// Target selects the lights.
type Target int

const (
	Display            Target = 1
	Keyboard           Target = 2
	DisplayAndKeyboard Target = 3
)

// LightOn switches the lights on for d (0: until changed); intensity 1..100, 0 for the phone's default.
func LightOn(t Target, d time.Duration, intensity int) error {
	return sys.Err("hwrm light on", sys.Light(int(t), 1, ms(d), intensity, 0, 0))
}

// LightOff switches the lights off for d (0: until changed); the phone's own rules (screen saver, a key press) may
// switch them on again.
func LightOff(t Target, d time.Duration) error {
	return sys.Err("hwrm light off", sys.Light(int(t), 0, ms(d), 0, 0, 0))
}

// LightBlink blinks the lights for d (0: until changed): on for on, off for off (both 0: the phone's default
// cycle); intensity 1..100, 0 for the default.
func LightBlink(t Target, d, on, off time.Duration, intensity int) error {
	return sys.Err("hwrm light blink", sys.Light(int(t), 2, ms(d), intensity, ms(on), ms(off)))
}
