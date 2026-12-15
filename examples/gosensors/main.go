// gosensors: test of gosym/symbian/telephony (CTelephony) and hwrm's power state. It prints every value once, then
// each change for a while (gosensors [SECONDS], default 60): change the battery, the charger or flight mode on the
// phone or in the emulator meanwhile. gosensors SECONDS NAME...: only those watchers (power, battery, signal, indicat,
// flight, register).
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"gosym/symbian"
	"gosym/symbian/hwrm"
	"gosym/symbian/telephony"
)

func show(name string, v any, err error) {
	if err != nil {
		fmt.Printf("%-9s FAIL %v\n", name, err)
		return
	}
	fmt.Printf("%-9s %+v\n", name, v)
}

func main() {
	secs := 60
	if len(os.Args) > 1 {
		if n, err := strconv.Atoi(os.Args[1]); err == nil {
			secs = n
		}
	}
	t0 := time.Now()
	ps, err := hwrm.ReadPowerState()
	show("power", fmt.Sprintf("level %d (%d%%), battery %v, charger %v", ps.BatteryLevel, ps.BatteryLevel.Percent(),
		ps.BatteryStatus, ps.ChargingStatus), err)

	tel, err := telephony.Open()
	if err != nil {
		show("open", nil, err)
		return
	}
	id, err := tel.PhoneID()
	show("phoneid", id, err)
	b, err := tel.BatteryInfo()
	show("battery", fmt.Sprintf("%v, %d%%", b.Status, b.ChargeLevel), err)
	s, err := tel.SignalStrength()
	show("signal", fmt.Sprintf("%d dBm, %d bars", s.Strength, s.Bars), err)
	ind, err := tel.Indicator()
	ch, chOK := ind.ChargerConnected()
	nw, nwOK := ind.NetworkAvailable()
	call, callOK := ind.CallInProgress()
	show("indicat", fmt.Sprintf("charger %v (%v), network %v (%v), call %v (%v)", ch, chOK, nw, nwOK, call, callOK), err)
	fm, err := tel.FlightMode()
	show("flight", fm, err)
	reg, err := tel.NetworkRegistration()
	show("register", reg, err)
	nn, err := tel.NetworkName()
	show("netname", nn, err)
	op, err := tel.OperatorName()
	show("operator", op, err)
	ni, err := tel.NetworkInfo()
	show("netinfo", ni, err)
	fmt.Printf("reads in %v; watching changes for %d s\n", time.Since(t0).Round(time.Millisecond), secs)

	end := time.Now().Add(time.Duration(secs) * time.Second)
	done := make(chan struct{})
	only := map[string]bool{}
	for _, a := range os.Args[min(2, len(os.Args)):] {
		only[a] = true
	}
	n := 0
	watch := func(name string, f func() (any, error)) {
		if len(only) > 0 && !only[name] {
			return
		}
		n++
		go func() {
			for time.Now().Before(end) {
				v, err := f()
				if err != nil {
					if !time.Now().Before(end) {
						break
					}
					show("~"+name, nil, err)
					break
				}
				fmt.Printf("%v ~%-8s %+v\n", time.Since(t0).Round(time.Second), name, v)
			}
			done <- struct{}{}
		}()
	}
	pw, err := hwrm.WatchPowerState()
	if err != nil {
		show("~power", nil, err)
	}
	if pw != nil {
		watch("power", func() (any, error) {
			p, err := pw.Next(end)
			return fmt.Sprintf("level %d, battery %v, charger %v", p.BatteryLevel, p.BatteryStatus, p.ChargingStatus), err
		})
	}
	watch("battery", func() (any, error) { v, err := tel.NotifyBatteryInfo(end); return v, err })
	watch("signal", func() (any, error) { v, err := tel.NotifySignalStrength(end); return v, err })
	watch("indicat", func() (any, error) { v, err := tel.NotifyIndicator(end); return v, err })
	watch("flight", func() (any, error) { v, err := tel.NotifyFlightMode(end); return v, err })
	watch("register", func() (any, error) { v, err := tel.NotifyNetworkRegistration(end); return v, err })
	for i := 0; i < n; i++ {
		<-done
	}
	if pw != nil {
		pw.Close()
	}
	symbian.Log("gosensors: done")
	fmt.Println("done")
}
