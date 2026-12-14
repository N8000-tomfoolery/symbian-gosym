//go:build !gosym_native

package symbian

import "errors"

// SetIAP sets the access point for the phone's connection (native backend only; no effect here).
func SetIAP(id int) {}

// IAP returns the phone's access point (native backend only; 0 here).
func IAP() int { return 0 }

// NetUp starts the phone's network connection (native backend only). On the desktop the network is just there;
// the wasm backends have no networking.
func NetUp() (int, error) {
	if OnPhone {
		return 0, errors.New("symbian: networking needs compiler = \"tinygo-native\"")
	}
	return 0, nil
}
