// Package metrics publishes a gosym program's numbers as Symbian Publish & Subscribe properties, like expvar:
// the runtime's (uptime, heap, allocations) and the program's own counters.
//
//	import _ "gosym/symbian/metrics/auto"     // runtime numbers every 2 s, no code needed
//
//	reqs := metrics.Counter("requests")         // own counters; Start publishes them too
//	metrics.Start(2 * time.Second)
//	reqs.Add(1)
//
// Layout in the program's own category (its SID = UID3; any process may read, only the program writes):
//
//	key 1, 2, ...   one 32-bit integer per metric, in registration order (the runtime's first, see below)
//	key 0xFF        the number of JSON chunks
//	key 0x100 + i   chunk i of a JSON object {"name": value, ...}, at most 250 bytes each
//
// Read them on the PC with `gosym metrics DIR` (qembian), on the phone with tools/gotop or diag5800's Publish &
// Subscribe page, or from Go with Read.
// Runtime metrics (keys 1..9): uptime_s, heap_alloc, heap_sys, total_alloc, mallocs, frees, live_objects, goroutines,
// wakeups.
package metrics

import (
	"runtime"
	"strconv"
	"sync"
	"time"

	"gosym/symbian/internal/sys"
	"gosym/symbian/property"
)

const (
	keyChunks = 0xFF
	keyJSON   = 0x100
	chunkSize = 250
)

// A Metric is one published number.
type Metric struct {
	name    string
	key     uint32
	v       int64
	defined bool
}

var (
	mu      sync.Mutex
	all     []*Metric
	started bool
	start   = time.Now()
	nChunks = -1

	uptime, heapAlloc, heapSys, totalAlloc, mallocs, frees, live, goroutines, wakeups *Metric
)

func init() {
	uptime = Counter("uptime_s")
	heapAlloc = Counter("heap_alloc")
	heapSys = Counter("heap_sys")
	totalAlloc = Counter("total_alloc")
	mallocs = Counter("mallocs")
	frees = Counter("frees")
	live = Counter("live_objects")
	goroutines = Counter("goroutines") // gosym's TinyGo counts them (runtime.NumGoroutine)
	wakeups = Counter("wakeups")       // returns of the Go thread from kernel waits (battery while idle)
}

// Counter registers a metric (or returns the one with this name). Use Add for counts and Set for gauges.
func Counter(name string) *Metric {
	mu.Lock()
	defer mu.Unlock()
	for _, m := range all {
		if m.name == name {
			return m
		}
	}
	m := &Metric{name: name, key: uint32(len(all) + 1)}
	all = append(all, m)
	return m
}

func (m *Metric) Add(d int64)  { m.v += d }
func (m *Metric) Set(v int64)  { m.v = v }
func (m *Metric) Value() int64 { return m.v }
func (m *Metric) Name() string { return m.name }

// Publish writes all metrics now.
func Publish() error {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	uptime.Set(int64(time.Since(start) / time.Second))
	heapAlloc.Set(int64(ms.HeapAlloc))
	heapSys.Set(int64(ms.HeapSys))
	totalAlloc.Set(int64(ms.TotalAlloc))
	mallocs.Set(int64(ms.Mallocs))
	frees.Set(int64(ms.Frees))
	live.Set(int64(ms.Mallocs - ms.Frees))
	goroutines.Set(int64(runtime.NumGoroutine()))
	wakeups.Set(int64(sys.Wakeups()))

	cat := property.Own()
	mu.Lock()
	list := append([]*Metric(nil), all...)
	mu.Unlock()

	json := []byte{'{'}
	var firstErr error
	for i, m := range list {
		if !m.defined {
			if err := property.Define(cat, m.key, property.Int, true); err != nil && firstErr == nil {
				firstErr = err
			}
			m.defined = true
		}
		v := m.v
		if v > 0x7fffffff {
			v = 0x7fffffff
		} else if v < -0x80000000 {
			v = -0x80000000
		}
		if err := property.SetInt(cat, m.key, int(v)); err != nil && firstErr == nil {
			firstErr = err
		}
		if i > 0 {
			json = append(json, ',')
		}
		json = strconv.AppendQuote(json, m.name)
		json = append(json, ':')
		json = strconv.AppendInt(json, m.v, 10)
	}
	json = append(json, '}')

	n := (len(json) + chunkSize - 1) / chunkSize
	for i := 0; i < n; i++ {
		end := (i + 1) * chunkSize
		if end > len(json) {
			end = len(json)
		}
		key := uint32(keyJSON + i)
		if i >= nChunks {
			property.Define(cat, key, property.Bytes, true)
		}
		if err := property.SetBytes(cat, key, json[i*chunkSize:end]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if nChunks < 0 {
		property.Define(cat, keyChunks, property.Int, true)
	}
	if n > nChunks {
		nChunks = n
	}
	property.SetInt(cat, keyChunks, n)
	return firstErr
}

// Start publishes every interval in a goroutine (once; later calls do nothing).
func Start(every time.Duration) {
	mu.Lock()
	if started {
		mu.Unlock()
		return
	}
	started = true
	mu.Unlock()
	go func() {
		for {
			Publish()
			time.Sleep(every)
		}
	}()
}
