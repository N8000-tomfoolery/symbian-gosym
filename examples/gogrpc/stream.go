package main

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "gogrpc/streampb"
)

// streamTests runs the Stream service tests (streampb/stream.proto) on conn: every gRPC call type, large messages,
// several streams at once, cancellation, deadlines and error statuses. Each test prints one PASS or FAIL line.
// Returns the number of failed tests.
func streamTests(conn *grpc.ClientConn) int {
	c := pb.NewStreamClient(conn)
	tests := []struct {
		name string
		run  func(pb.StreamClient) (string, error)
	}{
		{"unary 1 KB", func(c pb.StreamClient) (string, error) { return echo(c, 1<<10) }},
		{"unary 64 KB", func(c pb.StreamClient) (string, error) { return echo(c, 64<<10) }},
		{"unary 1 MB", func(c pb.StreamClient) (string, error) { return echo(c, 1<<20) }},
		{"server stream 200 x 1 KB", func(c pb.StreamClient) (string, error) { return download(c, 200, 1<<10) }},
		{"server stream 32 x 128 KB", func(c pb.StreamClient) (string, error) { return download(c, 32, 128<<10) }},
		{"client stream 200 x 1 KB", func(c pb.StreamClient) (string, error) { return upload(c, 200, 1<<10) }},
		{"client stream 32 x 128 KB", func(c pb.StreamClient) (string, error) { return upload(c, 32, 128<<10) }},
		{"bidi ping-pong 50 x 100 B", func(c pb.StreamClient) (string, error) { return pingPong(c, 50, 100) }},
		{"4 bidi streams + 1 server stream at once", parallel},
		{"cancel a server stream", cancelStream},
		{"deadline on a server stream", deadline},
		{"error status from the server", errorStatus},
		{"unary after the cancelled streams", func(c pb.StreamClient) (string, error) { return echo(c, 1<<10) }},
	}
	failed := 0
	for _, t := range tests {
		t0 := time.Now()
		info, err := t.run(c)
		d := time.Since(t0).Round(time.Millisecond)
		if err != nil {
			failed++
			fmt.Printf("FAIL %s: %v (%v)\n", t.name, err, d)
			continue
		}
		fmt.Printf("PASS %s: %s (%v)\n", t.name, info, d)
	}
	fmt.Printf("stream tests: %d of %d passed\n", len(tests)-failed, len(tests))
	return failed
}

func echo(c pb.StreamClient, size int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	in := pb.NewChunk(7, size)
	t := time.Now()
	out, err := c.Echo(ctx, in)
	if err != nil {
		return "", err
	}
	if !out.Expected(7, size) {
		return "", fmt.Errorf("reply differs: seq %d, %d bytes, valid %v", out.GetSeq(), len(out.GetData()), out.Valid())
	}
	return rate(2*size, time.Since(t)), nil
}

func download(c pb.StreamClient, count, size int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	t := time.Now()
	s, err := c.Download(ctx, &pb.DownloadRequest{Count: int32(count), Size: int32(size)})
	if err != nil {
		return "", err
	}
	n := 0
	var first time.Duration
	for {
		ch, err := s.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("after %d chunks: %w", n, err)
		}
		if n == 0 {
			first = time.Since(t)
		}
		if !ch.Expected(n, size) {
			return "", fmt.Errorf("chunk %d wrong: seq %d, %d bytes, valid %v", n, ch.GetSeq(), len(ch.GetData()), ch.Valid())
		}
		n++
	}
	if n != count {
		return "", fmt.Errorf("%d chunks, want %d", n, count)
	}
	return fmt.Sprintf("%d chunks checked, first after %v, %s", n, first.Round(time.Millisecond), rate(count*size, time.Since(t))), nil
}

func upload(c pb.StreamClient, count, size int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	t := time.Now()
	s, err := c.Upload(ctx)
	if err != nil {
		return "", err
	}
	h := crc32.NewIEEE()
	for i := 0; i < count; i++ {
		ch := pb.NewChunk(i, size)
		h.Write(ch.Data)
		if err := s.Send(ch); err != nil {
			return "", fmt.Errorf("send %d: %w", i, err)
		}
	}
	sum, err := s.CloseAndRecv()
	if err != nil {
		return "", err
	}
	if int(sum.GetCount()) != count || sum.GetBytes() != int64(count*size) || sum.GetCrc32() != h.Sum32() || sum.GetBad() != 0 {
		return "", fmt.Errorf("server saw %d chunks, %d bytes, crc %08x (want %08x), %d bad", sum.GetCount(), sum.GetBytes(), sum.GetCrc32(), h.Sum32(), sum.GetBad())
	}
	return fmt.Sprintf("server checked %d chunks, crc %08x, %s", sum.GetCount(), sum.GetCrc32(), rate(count*size, time.Since(t))), nil
}

func pingPong(c pb.StreamClient, rounds, size int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := c.Chat(ctx)
	if err != nil {
		return "", err
	}
	var min, max, total time.Duration
	for i := 0; i < rounds; i++ {
		t := time.Now()
		if err := s.Send(pb.NewChunk(i, size)); err != nil {
			return "", fmt.Errorf("send %d: %w", i, err)
		}
		ch, err := s.Recv()
		if err != nil {
			return "", fmt.Errorf("recv %d: %w", i, err)
		}
		if !ch.Expected(i, size) {
			return "", fmt.Errorf("reply %d wrong", i)
		}
		d := time.Since(t)
		total += d
		if i == 0 || d < min {
			min = d
		}
		if d > max {
			max = d
		}
	}
	if err := s.CloseSend(); err != nil {
		return "", err
	}
	if _, err := s.Recv(); err != io.EOF {
		return "", fmt.Errorf("end of stream: %v, want EOF", err)
	}
	return fmt.Sprintf("round trip min %v, avg %v, max %v", min.Round(time.Millisecond),
		(total / time.Duration(rounds)).Round(time.Millisecond), max.Round(time.Millisecond)), nil
}

// parallel runs four ping-pong streams and one server stream at the same time on the one connection (HTTP/2
// multiplexing).
func parallel(c pb.StreamClient) (string, error) {
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); _, errs[i] = pingPong(c, 20, 1<<10) }(i)
	}
	wg.Add(1)
	go func() { defer wg.Done(); _, errs[4] = download(c, 64, 16<<10) }()
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	return "80 round trips and 1 MB down, all checked", nil
}

// cancelStream starts a slow server stream, cancels it after 5 chunks and expects codes.Canceled at once.
func cancelStream(c pb.StreamClient) (string, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := c.Download(ctx, &pb.DownloadRequest{Count: 1000, Size: 512, IntervalMs: 20})
	if err != nil {
		return "", err
	}
	for i := 0; i < 5; i++ {
		if _, err := s.Recv(); err != nil {
			return "", fmt.Errorf("recv %d: %w", i, err)
		}
	}
	t := time.Now()
	cancel()
	for {
		if _, err := s.Recv(); err != nil {
			if status.Code(err) != codes.Canceled {
				return "", fmt.Errorf("after cancel: %v, want Canceled", err)
			}
			return fmt.Sprintf("Canceled %v after cancel()", time.Since(t).Round(time.Millisecond)), nil
		}
		if time.Since(t) > 5*time.Second {
			return "", errors.New("stream still delivering 5 s after cancel()")
		}
	}
}

// deadline: a server stream that would take 10 s, with a 1 s deadline, must end with DeadlineExceeded.
func deadline(c pb.StreamClient) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	t := time.Now()
	s, err := c.Download(ctx, &pb.DownloadRequest{Count: 100, Size: 512, IntervalMs: 100})
	if err != nil {
		return "", err
	}
	n := 0
	for {
		if _, err := s.Recv(); err != nil {
			if status.Code(err) != codes.DeadlineExceeded {
				return "", fmt.Errorf("after %d chunks: %v, want DeadlineExceeded", n, err)
			}
			return fmt.Sprintf("DeadlineExceeded after %d chunks, %v", n, time.Since(t).Round(time.Millisecond)), nil
		}
		n++
	}
}

// errorStatus: the server answers with a status code and message; both must arrive (gRPC's trailers).
func errorStatus(c pb.StreamClient) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := c.Echo(ctx, &pb.Chunk{FailCode: int32(codes.FailedPrecondition), FailMessage: "test: ünïcode ✓"})
	st := status.Convert(err)
	if st.Code() != codes.FailedPrecondition || st.Message() != "test: ünïcode ✓" {
		return "", fmt.Errorf("got %v %q, want FailedPrecondition %q", st.Code(), st.Message(), "test: ünïcode ✓")
	}
	return fmt.Sprintf("%v %q", st.Code(), st.Message()), nil
}

func rate(bytes int, d time.Duration) string {
	kbs := float64(bytes) / 1024 / d.Seconds()
	return fmt.Sprintf("%d KB in %v = %.0f KB/s", bytes>>10, d.Round(time.Millisecond), kbs)
}
