// vfptest: floating point correctness and speed (gosym README "Floating point").
package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	_ "gosym/symbian"
)

var fails int

func check(name string, got, want float64) {
	if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
		fails++
		fmt.Printf("vfptest FAIL %s: got %v (%x) want %v (%x)\n", name, got, math.Float64bits(got), want, math.Float64bits(want))
	}
}

//go:noinline
func work(seed float64, n int) float64 {
	s := seed
	for i := 0; i < n; i++ {
		s = s*1.0000001 + math.Sqrt(float64(i)) - float64(float32(s)/3)
	}
	return s
}

// goroutines keep float values live across switches: each result must match the same work done alone.
func switches() {
	want := make([]float64, 8)
	for g := range want {
		want[g] = work(float64(g)+0.5, 2000)
	}
	res := make(chan [2]float64)
	for g := 0; g < 8; g++ {
		go func(g int) {
			a, b := float64(g)+0.25, float64(g)*1.5
			s := g + 0
			acc := 0.0
			for i := 0; i < 2000; i++ {
				acc = acc*1.0000001 + math.Sqrt(float64(i)) - float64(float32(acc)/3)
				if i%50 == 0 {
					time.Sleep(0) // a goroutine switch with a, b, acc live
				}
			}
			_ = s
			res <- [2]float64{float64(g), a + b + acc}
		}(g)
	}
	for i := 0; i < 8; i++ {
		r := <-res
		g := int(r[0])
		check(fmt.Sprintf("goroutine %d", g), r[1], float64(g)+0.25+float64(g)*1.5+work(0, 2000))
	}
	_ = want
}

// recover with floats live in callee-saved registers
func recovered(x float64) (r float64) {
	y := x * 3
	defer func() {
		recover()
		r = y + x
	}()
	if y > 0 {
		panic("vfptest") // TinyGo recovers explicit panics only (not runtime errors)
	}
	return 0
}

// num hides constants from the compiler, so that the operations run on the phone.
//
//go:noinline
func num(x float64) float64 { return x }

func main() {
	if len(os.Args) > 2 && os.Args[1] == "soak" {
		soak(os.Args[2])
		return
	}
	check("add", num(0.1)+num(0.2), 0.30000000000000004)
	check("mul", num(1.1)*num(1.1), 1.2100000000000002)
	check("div", num(1)/num(3), 0.3333333333333333)
	check("sqrt2", math.Sqrt(num(2)), 1.4142135623730951)
	check("floor", math.Floor(num(-2.5)), -3)
	check("pow", math.Pow(num(2), num(0.5)), 1.4142135623730951)
	check("exp", math.Exp(num(1)), math.E)
	check("log", math.Log(num(math.E)), 1)
	check("sin", math.Sin(num(math.Pi)/6), 0.49999999999999994)
	check("f32", float64(float32(num(1))/3), 0.3333333432674408)
	check("conv", float64(int64(num(-7))), -7)
	check("toint", float64(int(num(-7.9))), -7)
	check("uint", float64(uint32(num(4e9))), 4e9)
	f, _ := strconv.ParseFloat("6.02214076e23", 64)
	check("parse", f, 6.02214076e23)
	check("format", float64(len(strconv.FormatFloat(math.Pi, 'g', -1, 64))), 17)
	check("nan", math.NaN(), math.NaN())
	check("inf", math.Inf(1)-num(1), math.Inf(1))
	check("denormal", num(5e-324)/2*2, 0)
	check("recover", recovered(2), 8)
	check("min", min(num(1), num(2)), 1)
	check("max", max(num(1), num(2)), 2)
	check("min-0", 1/min(num(0), -num(0)), math.Inf(-1))
	check("max-0", 1/max(-num(0), num(0)), math.Inf(1))
	check("minNaN", min(num(1), math.NaN()), math.NaN())
	check("maxNaN", max(math.NaN(), num(1)), math.NaN())
	check("min32", float64(min(float32(num(3)), float32(num(-2)))), -2)
	switches()
	fmt.Printf("vfptest correctness: %d failures\n", fails)

	t0 := time.Now()
	s := work(1, 300000)
	d := time.Since(t0)
	t0 = time.Now()
	var sum float64
	for i := 1; i < 100000; i++ {
		sum += math.Sin(float64(i)) * math.Log(float64(i))
	}
	d2 := time.Since(t0)
	t0 = time.Now()
	a := make([]float32, 64*64)
	for i := range a {
		a[i] = float32(i%17) * 0.5
	}
	c := make([]float32, 64*64)
	for r := 0; r < 64; r++ {
		for k := 0; k < 64; k++ {
			v := a[r*64+k]
			for j := 0; j < 64; j++ {
				c[r*64+j] += v * a[k*64+j]
			}
		}
	}
	d3 := time.Since(t0)
	t0 = time.Now()
	var x uint32 = 1
	for i := 0; i < 3000000; i++ {
		x = x*1664525 + 1013904223
		x ^= x >> 13
	}
	d4 := time.Since(t0)
	fmt.Printf("vfptest speed: float loop %d ms (%.6g), sin*log %d ms (%.6g), matmul32 %d ms (%g), int loop %d ms (%d)\n",
		d.Milliseconds(), s, d2.Milliseconds(), sum, d3.Milliseconds(), c[4095], d4.Milliseconds(), x)
}

// soak repeats a float computation for SECONDS and compares every result with the first: run two copies at once to
// check that the kernel keeps each thread's VFP registers across thread switches.
func soak(arg string) {
	secs, _ := strconv.Atoi(arg)
	var want [4]float64
	for i := range want {
		want[i] = work(num(float64(i)+1), 20000)
	}
	end := time.Now().Add(time.Duration(secs) * time.Second)
	n, bad := 0, 0
	for time.Now().Before(end) {
		if got := work(num(float64(n%4)+1), 20000); got != want[n%4] {
			bad++
		}
		n++
	}
	fmt.Printf("vfptest soak: %d runs, %d wrong (%v)\n", n, bad, want[0])
}
