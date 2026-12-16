//go:build !gosym_kernel

package kernel

import "testing"

func TestServeHost(t *testing.T) {
	go Serve(func(r *Request) {
		switch r.Func {
		case 0:
			r.Reply(KErrNone, append([]byte("echo:"), r.In...))
		case 1:
			// no reply: KErrNotSupported
		}
	})
	if got := <-Inject(0, []byte("hi"), 64); got.Result != 0 || string(got.Out) != "echo:hi" {
		t.Fatalf("echo: %+v", got)
	}
	if got := <-Inject(0, []byte("hello"), 4); got.Result != KErrOverflow || string(got.Out) != "echo" {
		t.Fatalf("overflow: %+v", got)
	}
	if got := <-Inject(1, nil, 64); got.Result != KErrNotSupported {
		t.Fatalf("no reply: %+v", got)
	}
}
