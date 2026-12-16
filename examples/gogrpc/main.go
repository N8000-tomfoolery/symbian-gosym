// gogrpc: gRPC from the 5800 (grpc-go, built with gosym's module patches): health checks, then the Stream service
// tests (stream.go: every call type, large messages, parallel streams, cancellation, deadlines, error statuses).
//
//	gogrpc [TARGET [SERVERNAME]]
//
// TARGET: host:port of a gRPC server (default 10.0.3.2:50051, the PC as qembian's Wi-Fi sees it). With SERVERNAME:
// TLS through the phone's TLS stack (systls.go), SERVERNAME for SNI and the certificate check. Without: plaintext.
// PC side: test-server.sh (plaintext on 50051, TLS on 50052 with a test CA). Exit status 1 when a test failed.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/grpclog"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"gosym/symbian"
)

func main() {
	target, serverName := "10.0.3.2:50051", ""
	if len(os.Args) > 1 {
		target = os.Args[1]
	}
	if len(os.Args) > 2 {
		serverName = os.Args[2]
	}
	// gRPC's warnings and errors to stderr; its info lines are many and slow on the phone's console.
	grpclog.SetLoggerV2(grpclog.NewLoggerV2(io.Discard, os.Stderr, os.Stderr))
	if symbian.OnPhone {
		t := time.Now()
		if _, err := symbian.NetUp(); err != nil {
			fail("network", err)
		}
		fmt.Println("network up, IAP", symbian.IAP(), "in", time.Since(t).Round(time.Millisecond))
	}

	opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	mode := "plaintext"
	if serverName != "" {
		opts = systemTLSOptions(serverName)
		mode = "TLS through the phone's TLS stack, server name " + serverName
	}
	// passthrough: the target goes to the dialer as it is (gRPC's DNS resolver works too: A records only).
	conn, err := grpc.NewClient("passthrough:///"+target, opts...)
	if err != nil {
		fail("client", err)
	}
	fmt.Println("gRPC to", target, "("+mode+")")
	c := healthpb.NewHealthClient(conn)
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		t := time.Now()
		r, err := c.Check(ctx, &healthpb.HealthCheckRequest{})
		cancel()
		if err != nil {
			fail("Check", err)
		}
		fmt.Println("Check:", r.GetStatus(), "in", time.Since(t).Round(time.Millisecond))
	}
	failed := streamTests(conn)
	t := time.Now()
	conn.Close()
	fmt.Println("closed in", time.Since(t).Round(time.Millisecond))
	if failed > 0 {
		os.Exit(1)
	}
	fmt.Println("done")
}

func fail(what string, err error) {
	fmt.Println(what+":", err)
	os.Exit(1)
}
