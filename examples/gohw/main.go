// gohw: self-test of gosym/symbian/hwrm (vibration, lights) and gosym/symbian/sound (tones). It vibrates, blinks the
// display light and plays the public warning attention signal (853 Hz + 960 Hz, as CMAS and EU-Alert phones do).
// Run: ./gosym run examples/gohw. An argument "file PATH" also plays a sound file.
package main

import (
	"fmt"
	"math"
	"os"
	"time"

	"gosym/symbian/hwrm"
	"gosym/symbian/sound"
)

var failed int

func check(name string, err error, detail ...interface{}) {
	status := "ok  "
	if err != nil {
		status = "FAIL"
		failed++
	}
	fmt.Printf("%s %-20s %v %v\n", status, name, err, fmt.Sprint(detail...))
}

func main() {
	on, err := hwrm.VibraEnabled()
	check("vibra setting", err, "on=", on)
	check("vibrate 1 s", hwrm.Vibrate(time.Second, 0))
	check("light blink 3 s", hwrm.LightBlink(hwrm.Display, 3*time.Second, 300*time.Millisecond, 300*time.Millisecond, 100))

	start := time.Now()
	check("dual tone start", sound.Tone(853, 960, time.Second, nil))
	check("playing", nil, sound.Playing())
	err = sound.Wait(time.Now().Add(10 * time.Second))
	check("dual tone end", err, time.Since(start).Round(100*time.Millisecond))

	o := sound.Default
	o.Repeats, o.Silence = 2, 300*time.Millisecond
	start = time.Now()
	check("tone x3 start", sound.Tone(960, 0, 400*time.Millisecond, &o))
	err = sound.Wait(time.Now().Add(10 * time.Second))
	check("tone x3 end", err, time.Since(start).Round(100*time.Millisecond))

	o.Repeats = sound.Forever
	check("forever start", sound.Tone(853, 0, 200*time.Millisecond, &o))
	time.Sleep(1500 * time.Millisecond)
	check("still playing", nil, sound.Playing())
	sound.Stop()
	err = sound.Wait(time.Now().Add(5 * time.Second))
	check("stop", nilIfCancel(err), err)

	// the same signal as a WAV made here: plays through DevSound on the Symbian side (MMF tones go to the modem)
	wav := sound.PCM16WAV(8000, dualTone(853, 960, 8000, time.Second))
	start = time.Now()
	check("wav start", sound.Data(wav, nil), len(wav), " bytes")
	err = sound.Wait(time.Now().Add(10 * time.Second))
	check("wav end", err, time.Since(start).Round(100*time.Millisecond))

	if len(os.Args) == 3 && os.Args[1] == "file" {
		check("file start", sound.File(os.Args[2], nil))
		check("file end", sound.Wait(time.Now().Add(30*time.Second)))
	}
	check("light on 2 s", hwrm.LightOn(hwrm.Display, 2*time.Second, 0))
	check("vibra stop", hwrm.StopVibra())
	fmt.Printf("done, %d failed\n", failed)
}

// dualTone makes d of f1 + f2 Hz at rate Hz, each at a third of full scale.
func dualTone(f1, f2, rate int, d time.Duration) []int16 {
	n := int(d * time.Duration(rate) / time.Second)
	s := make([]int16, n)
	for i := range s {
		x := math.Sin(2*math.Pi*float64(f1)*float64(i)/float64(rate)) +
			math.Sin(2*math.Pi*float64(f2)*float64(i)/float64(rate))
		s[i] = int16(x * 32767 / 3)
	}
	return s
}

func nilIfCancel(err error) error {
	if err != nil && err.Error() == "symbian sound: cancelled (-3)" {
		return nil
	}
	return err
}
