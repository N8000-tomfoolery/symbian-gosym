// testcrash crashes on purpose (for gocrash's test): a write to address 8 in its own C code, or with the argument
// "rom" the same write inside ROM code (Mem::Copy in euser.dll).
package main

import (
	"fmt"
	"os"

	_ "gosym/symbian"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "rom" {
		fmt.Println("testcrash: Mem::Copy to address 8")
		crashROM()
	} else {
		fmt.Println("testcrash: writing to address 8")
		crash()
	}
	fmt.Println("testcrash: still alive?")
}
