// The PC side of examples/gogrpc: gRPC health servers on 127.0.0.1 (qembian's Wi-Fi shows it to the phone as
// 10.0.3.2): plaintext on 50051, TLS on 50052 with CERTDIR/server.pem and server.key (test-server.sh makes them).
// Each call is logged with the TLS version, cipher suite, ALPN protocol and server name.
//
//	server CERTDIR
//
// The TLS server also accepts what the ROM's ssl.dll offers (TLS 1.0, RSA key exchange, AES-CBC); start it with
// GRPC_ENFORCE_ALPN_ENABLED=false for a TLS stack without ALPN (test-server.sh does).
package main

import (
	"context"
	"crypto/tls"
	"log"
	"net"
	"os"
	"path/filepath"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/peer"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: server CERTDIR")
	}
	dir := os.Args[1]
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "server.pem"), filepath.Join(dir, "server.key"))
	if err != nil {
		log.Fatal(err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS10, // the ROM's ssl.dll: TLS 1.0, RSA key exchange, AES-CBC
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305, tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_128_CBC_SHA,
			tls.TLS_RSA_WITH_AES_256_CBC_SHA, tls.TLS_RSA_WITH_3DES_EDE_CBC_SHA,
		},
	}
	mk := func(addr string, creds grpc.ServerOption) {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			log.Fatal(err)
		}
		opts := []grpc.ServerOption{grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			p, _ := peer.FromContext(ctx)
			sec := "plain"
			if ti, ok := p.AuthInfo.(credentials.TLSInfo); ok {
				st := ti.State
				sec = tls.VersionName(st.Version) + " " + tls.CipherSuiteName(st.CipherSuite) + " alpn=" + st.NegotiatedProtocol + " sni=" + st.ServerName
			}
			log.Printf("%s: call %s from %v [%s]", addr, info.FullMethod, p.Addr, sec)
			return h(ctx, req)
		})}
		if creds != nil {
			opts = append(opts, creds)
		}
		s := grpc.NewServer(opts...)
		hs := health.NewServer()
		hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
		healthpb.RegisterHealthServer(s, hs)
		log.Printf("grpc health server on %s", addr)
		go func() { log.Fatal(s.Serve(l)) }()
	}
	mk("127.0.0.1:50051", nil)
	mk("127.0.0.1:50052", grpc.Creds(credentials.NewTLS(cfg)))
	select {}
}
