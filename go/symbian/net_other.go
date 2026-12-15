//go:build !gosym_native

package symbian

import (
	"context"
	"errors"
	"net"
)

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

// TLSConn is a TLS connection through the phone's TLS stack (native backend only, tls_native.go).
type TLSConn struct{ net.Conn }

// NegotiatedProtocol is the protocol ALPN chose (native backend only).
func (c *TLSConn) NegotiatedProtocol() string { return "" }

// ALPNSupported reports whether the phone's TLS stack supports ALPN (native backend only).
func (c *TLSConn) ALPNSupported() bool { return false }

// DialTLS does TLS through the phone's TLS stack (native backend only, tls_native.go).
func DialTLS(ctx context.Context, addr, serverName string, alpn []string) (*TLSConn, error) {
	return nil, errors.New("symbian: DialTLS needs compiler = \"tinygo-native\" on the phone")
}
