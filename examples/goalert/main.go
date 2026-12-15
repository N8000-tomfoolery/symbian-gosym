// goalert: how a Go app raises an alert: it waits in the background, then comes to the front above other apps
// (ui.Foreground), shows the text, plays the public warning attention signal (853 Hz + 960 Hz, made as a WAV:
// sound.PCM16WAV), vibrates and blinks the display light (hwrm) until the user stops it. It raises one for every cell
// broadcast message in the warning range (cbs), and on the menu's "Test in 5 s". Steps go to the debug log
// ("gosym log: goalert ...").
package main

import (
	"fmt"
	"math"
	"time"

	"gosym/symbian"
	"gosym/symbian/cbs"
	"gosym/symbian/hwrm"
	"gosym/symbian/sound"
	"gosym/symbian/ui"
)

const (
	cmdTest = 1
	cmdStop = 2
)

func logf(format string, a ...any) { symbian.Log("goalert " + fmt.Sprintf(format, a...)) }

// attention is the CMAS / EU-Alert attention signal pattern: 2 s, 0.5 s pause, 0.5 s, 0.5 s pause, 0.5 s, then a
// pause before it repeats.
func attention() []byte {
	const rate = 8000
	var s []int16
	tone := func(d time.Duration) {
		n := int(d * rate / time.Second)
		for i := 0; i < n; i++ {
			x := math.Sin(2*math.Pi*853*float64(i)/rate) + math.Sin(2*math.Pi*960*float64(i)/rate)
			s = append(s, int16(x*32767/2.2))
		}
	}
	pause := func(d time.Duration) { s = append(s, make([]int16, int(d*rate/time.Second))...) }
	tone(2 * time.Second)
	pause(500 * time.Millisecond)
	tone(500 * time.Millisecond)
	pause(500 * time.Millisecond)
	tone(500 * time.Millisecond)
	pause(time.Second)
	return sound.PCM16WAV(rate, s)
}

func main() {
	signal := attention()
	alerts := make(chan string, 4)
	go func() { // cell broadcast: every warning-range message raises an alert
		r, err := cbs.Open(cbs.Options{})
		if err != nil {
			logf("cbs: %v", err)
			return
		}
		for {
			m, err := r.Next(time.Time{})
			if err != nil {
				logf("cbs: %v", err)
				return
			}
			logf("cbs message %d: %s", m.ID, m.Text)
			if m.Warning() || m.ID == 919 {
				alerts <- m.Text
			}
		}
	}()
	err := ui.Run(func(app *ui.App) error {
		app.SetTitle("Alert test")
		app.SetMenu(ui.Item{ID: cmdTest, Text: "Test in 5 s"}, ui.Item{ID: cmdStop, Text: "Stop alarm"})
		app.SetText("Waiting for warnings.\nOptions > Test in 5 s sends this app to the back and raises a test alert.")
		ringing := false
		raise := func(text string) {
			logf("raise: %v", app.Foreground(true))
			app.SetTitle("WARNING")
			app.SetText(text)
			o := sound.Default
			o.Repeats = sound.Forever
			logf("sound: %v", sound.Data(signal, &o))
			logf("vibra: %v", hwrm.Vibrate(30*time.Second, 0))
			logf("light: %v", hwrm.LightBlink(hwrm.Display, 30*time.Second, 400*time.Millisecond, 400*time.Millisecond, 100))
			ringing = true
		}
		stop := func() {
			if !ringing {
				return
			}
			sound.Stop()
			hwrm.StopVibra()
			hwrm.LightOn(hwrm.Display, 0, 0)
			app.Background()
			app.Foreground(false) // keep it in front, but not above other apps any more
			app.SetTitle("Alert test")
			ringing = false
			logf("stopped")
		}
		for {
			select {
			case text := <-alerts:
				raise(text)
			case ev := <-app.Events():
				switch {
				case ev.Kind == ui.Command && ev.ID == cmdTest:
					logf("test: background %v", app.Background())
					go func() { time.Sleep(5 * time.Second); alerts <- "TEST ALERT\nThis is a test of goalert." }()
				case ev.Kind == ui.Command && ev.ID == cmdStop:
					stop()
				case ev.Kind == ui.Exit:
					stop()
					return nil
				}
			}
		}
	})
	if err != nil {
		logf("run: %v", err)
	}
}
