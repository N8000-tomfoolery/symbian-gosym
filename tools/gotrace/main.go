// gotrace: BTrace on the phone, analysed by Go in the kernel (gotrace.ldd, driver/).
//
//	gotrace [SECONDS [CATEGORY,...]]     default 10 s, categories 3,4 (thread names, CPU usage)
//
// It prints the report: records per second and dropped, CPU time and switches per thread, interrupt and IDFC time,
// and how long Go in the kernel took per record.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	_ "gosym/symbian"
	"gosym/symbian/kdriver"
)

func main() {
	secs, cats := 10, []int{3, 4}
	if len(os.Args) > 1 {
		secs, _ = strconv.Atoi(os.Args[1])
	}
	if len(os.Args) > 2 {
		cats = nil
		for _, f := range strings.Split(os.Args[2], ",") {
			if c, err := strconv.Atoi(f); err == nil {
				cats = append(cats, c)
			}
		}
	}
	var mask uint32
	for _, c := range cats {
		mask |= 1 << uint(c)
	}
	ch, err := kdriver.Open("gotrace")
	if err != nil {
		fmt.Println("open gotrace.ldd:", err)
		os.Exit(1)
	}
	defer ch.Close()
	in := make([]byte, 8)
	binary.LittleEndian.PutUint32(in, mask)
	binary.LittleEndian.PutUint32(in[4:], 256*1024) // 1 MB ring
	if _, _, err := ch.Call(0, in, 0); err != nil {
		fmt.Println("start:", err)
		os.Exit(1)
	}
	fmt.Printf("gotrace: categories %v for %d s\n", cats, secs)
	time.Sleep(time.Duration(secs) * time.Second)
	if _, _, err := ch.Call(1, nil, 0); err != nil {
		fmt.Println("stop:", err)
	}
	rep, _, err := ch.Call(2, nil, 8000)
	if err != nil {
		fmt.Println("report:", err)
		os.Exit(1)
	}
	fmt.Print(string(rep))
}
