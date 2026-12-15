// Package proc lists the gosym programs that run on the phone: every gosym EXE (any backend, with or without
// gosym/symbian/metrics) runs its Go code in a thread named "gosym", and this package finds them through that
// thread. No capabilities are needed.
//
//	ps, err := proc.List()
//	for _, p := range ps {
//		fmt.Println(p.PID, p.Name, p.CPU)
//		vals, _ := metrics.Read(p.SID) // what the program publishes, if it uses gosym/symbian/metrics
//	}
package proc

import (
	"encoding/binary"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
)

// Info describes one running gosym program.
type Info struct {
	FullName       string        // kernel name of the process, for example "golib[e5800a96]0001"
	Name           string        // without the "[uid]instance" part: "golib"
	PID            uint32        // process id
	TID            uint32        // id of the gosym (Go) thread
	SID            uint32        // secure id (= UID3): the Publish & Subscribe category of its metrics
	Threads        int           // threads of the process
	Priority       int           // process priority (TProcessPriority: 350 foreground, 250 background, ...)
	ThreadPriority int           // the Go thread's priority (TThreadPriority)
	CPU            time.Duration // CPU time of the Go thread; -1 when the kernel does not count it
	Code           uint32        // code size in bytes
	Data           uint32        // static data size in bytes (initialised + uninitialised)
	Self           bool          // this is the calling program
}

const maxProcs = 32

// List returns the running gosym programs, the caller included.
func List() ([]Info, error) {
	size := sys.ProcRecSize()
	if !sys.Supported || size <= 0 {
		return nil, sys.Err("proc list", -5)
	}
	buf := make([]byte, size*maxProcs)
	n := sys.ProcList(buf, maxProcs)
	if n < 0 {
		return nil, sys.Err("proc list", n)
	}
	if n > maxProcs {
		n = maxProcs
	}
	self := sys.OwnPID()
	le := binary.LittleEndian
	out := make([]Info, 0, n)
	for i := 0; i < n; i++ {
		r := buf[i*size : (i+1)*size]
		// Layout of TGsProcRec (runtime/symrt.cpp): 6 x 32 bits, CPU (64 bits, 8-aligned), code, data, name.
		nl := int(int32(le.Uint32(r[40:])))
		if nl < 0 || 44+nl > len(r) {
			nl = 0
		}
		in := Info{
			PID:            le.Uint32(r[0:]),
			SID:            le.Uint32(r[4:]),
			TID:            le.Uint32(r[8:]),
			Threads:        int(int32(le.Uint32(r[12:]))),
			Priority:       int(int32(le.Uint32(r[16:]))),
			ThreadPriority: int(int32(le.Uint32(r[20:]))),
			Code:           le.Uint32(r[32:]),
			Data:           le.Uint32(r[36:]),
			FullName:       string(r[44 : 44+nl]),
		}
		cpu := int64(le.Uint64(r[24:]))
		if cpu < 0 {
			in.CPU = -1
		} else {
			in.CPU = time.Duration(cpu) * time.Microsecond
		}
		in.Name = in.FullName
		if j := strings.IndexByte(in.Name, '['); j > 0 {
			in.Name = in.Name[:j]
		}
		in.Self = in.PID == self && self != 0
		out = append(out, in)
	}
	return out, nil
}
