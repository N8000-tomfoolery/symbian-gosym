# gosensors: test of the telephony and power state shims

A gosym project (`../../README.md`, section "Telephony and power state") that reads every value of
`gosym/symbian/telephony` (CTelephony) and `hwrm.ReadPowerState`, then prints each change for a while. UID3
0xE5800AC1, no capabilities (so `netinfo` fails with -46 unless ReadDeviceData is added).

```
./gosym run examples/gosensors -- 60                 # 60 s of change notifications
./gosym run examples/gosensors -- 60 power battery   # only those watchers (power battery signal indicat flight register)
```

Change the state while it watches: in qembian `sydb battery 20 charger charging`, `sydb battery off` (a session
with the host bridge), or the profile on the phone. `gosym run` prints the output only when the program ends: time the
changes from the session's serial log (`gosym: start gosensors`), not from the output.

Output in qembian (2026-12-16, Offline profile, `sydb battery 50 charger charging` after 11 s):

```
power     level 6 (85%), battery ok, charger not connected
phoneid   {Manufacturer:Nokia Model:5800 XpressMusic SerialNumber:490154203237518}
battery   power fault, 85%
signal    FAIL symbian get signal strength: access denied (-21)
indicat   charger false (true), network false (true), call false (true)
flight    on
register  denied
netname   FAIL symbian get network name: access denied (-21)
operator  FAIL symbian get operator name: access denied (-21)
netinfo   FAIL symbian get network info: access denied (-21)
reads in 3.338s; watching changes for 70 s
11s ~battery  {Status:power fault ChargeLevel:57}
11s ~power    level 6, battery ok, charger charging
11s ~power    level 4, battery ok, charger charging
done
```

In flight mode CTelephony refuses signal and network queries (-21).
