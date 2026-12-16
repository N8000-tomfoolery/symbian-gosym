// heaptest: free RAM and Go heap size while a program allocates (gosym heap commit test).
//
//	heaptest [MB [SECONDS]]     allocate MB (default 6) in 512 KB steps, then wait SECONDS (reading free RAM)
package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"

	_ "gosym/symbian"
)

func report(what string) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Printf("heaptest %s: free RAM %d KB, Go heap %d KB (in use %d KB)\n", what, freeKB(), m.Sys/1024, m.HeapAlloc/1024)
}

func main() {
	mb, secs := 6, 0
	if len(os.Args) > 1 {
		mb, _ = strconv.Atoi(os.Args[1])
	}
	if len(os.Args) > 2 {
		secs, _ = strconv.Atoi(os.Args[2])
	}
	report("start")
	var keep [][]byte
	for i := 0; i < mb*2; i++ {
		b := make([]byte, 512*1024)
		b[0], b[len(b)-1] = 1, 1
		keep = append(keep, b)
		if (i+1)%4 == 0 {
			report(fmt.Sprintf("%d MB", (i+1)/2))
		}
	}
	keep = nil
	runtime.GC()
	report("after GC")
	for i := 0; i < secs; i++ {
		time.Sleep(time.Second)
		if i%2 == 1 {
			report(fmt.Sprintf("wait %d s", i+1))
		}
	}
}
