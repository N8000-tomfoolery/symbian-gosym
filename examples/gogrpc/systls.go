package main

import (
	"context"
	"fmt"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"gosym/symbian"
)

// TLS through the phone's own TLS stack (CSecureSocket, ssl.dll; with symbian-gotls: TLS 1.3 and ALPN). The dialer
// makes the connection and does the handshake with symbian.DialTLS; systemTLS only hands the connection to gRPC as a
// secure one, so per-RPC credentials that require transport security (tokens) still work. The program needs no
// crypto/tls of its own: the certificate check, the roots and the TLS version are the phone's.

// systemTLSOptions are the dial options for a gRPC client over the phone's TLS stack. serverName: for SNI and the
// certificate's host name check.
func systemTLSOptions(serverName string) []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithTransportCredentials(systemTLS{}),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return symbian.DialTLS(ctx, addr, serverName, []string{"h2"})
		}),
	}
}

type systemTLS struct{}

// SystemTLSInfo is the AuthInfo of a connection over the phone's TLS stack.
type SystemTLSInfo struct {
	credentials.CommonAuthInfo
	ALPN string // the protocol ALPN chose ("h2"), or "" (a TLS stack without ALPN, such as the ROM's)
}

func (SystemTLSInfo) AuthType() string { return "symbian-tls" }

func (systemTLS) ClientHandshake(_ context.Context, _ string, c net.Conn) (net.Conn, credentials.AuthInfo, error) {
	tc, ok := c.(*symbian.TLSConn)
	if !ok {
		return nil, nil, fmt.Errorf("systemTLS: the dialer did not make a symbian.TLSConn (%T)", c)
	}
	return c, SystemTLSInfo{credentials.CommonAuthInfo{SecurityLevel: credentials.PrivacyAndIntegrity}, tc.NegotiatedProtocol()}, nil
}

func (systemTLS) ServerHandshake(net.Conn) (net.Conn, credentials.AuthInfo, error) {
	return nil, nil, fmt.Errorf("systemTLS: client only")
}

func (systemTLS) Info() credentials.ProtocolInfo {
	return credentials.ProtocolInfo{SecurityProtocol: "tls"}
}

func (s systemTLS) Clone() credentials.TransportCredentials { return s }

func (systemTLS) OverrideServerName(string) error { return nil }
