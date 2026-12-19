// goramdisk: a RAM disk under the phone's own FAT file system, with gosym/symbian/blockdev.
//
//	goramdisk [LETTER]      (default E: the drive needs a local drive, such as the memory card slot)
//
// It serves a 1 MiB FAT12 image from memory as the drive's block device, mounts the drive's file system (Nokia's
// FAT) on it, starts itself as a child ("goramdisk test LETTER") that writes and reads files through Go's os package
// (a program must not use files on a drive it serves itself: blockdev), unmounts (the drive's own media comes back)
// and checks that the data is in the RAM disk.
package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gosym/symbian/blockdev"
	"gosym/symbian/fileserver"
	"gosym/symbian/proc"
)

//go:embed disk.img.gz
var diskImage []byte // mkfs.fat -F 12 -n RAMDISK, with pc.txt

// ramDisk is a blockdev.Device in memory.
type ramDisk struct{ b []byte }

func (r *ramDisk) Size() int64 { return int64(len(r.b)) }
func (r *ramDisk) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r.b)) {
		return 0, io.EOF
	}
	return copy(p, r.b[off:]), nil
}
func (r *ramDisk) WriteAt(p []byte, off int64) (int, error) {
	if off+int64(len(p)) > int64(len(r.b)) {
		return 0, io.ErrShortWrite
	}
	return copy(r.b[off:], p), nil
}
func (r *ramDisk) Flush() error { return nil }

var fails int

func check(what string, ok bool, detail ...interface{}) {
	if ok {
		fmt.Println("PASS", what)
		return
	}
	fails++
	fmt.Println("FAIL", what, fmt.Sprint(detail...))
}

const resultFile = `C:\Data\goramdisk.txt`

// fileChecks runs in the child process: files on the RAM disk through Go's os package. The lines go to resultFile.
func fileChecks(l rune) {
	var out strings.Builder
	n := 0
	chk := func(what string, ok bool, detail ...interface{}) {
		if ok {
			fmt.Fprintln(&out, "PASS", what)
			return
		}
		n++
		fmt.Fprintln(&out, "FAIL", what, fmt.Sprint(detail...))
	}
	root := fmt.Sprintf(`%c:\`, l)
	got, err := os.ReadFile(root + "pc.txt")
	chk("read pc.txt (made on the PC)", err == nil && strings.HasPrefix(string(got), "written by mkfs"), string(got), err)
	data := bytes.Repeat([]byte("goramdisk "), 30000) // 300 KB
	t0 := time.Now()
	err = os.WriteFile(root+"go.bin", data, 0o644)
	chk("write 300 KB", err == nil, err)
	back, err := os.ReadFile(root + "go.bin")
	chk("read 300 KB back", err == nil && bytes.Equal(back, data), err)
	fmt.Fprintf(&out, "write+read 300 KB: %d ms\n", time.Since(t0).Milliseconds())
	err = os.MkdirAll(root+`dir\sub`, 0o755)
	chk(`MkdirAll dir\sub`, err == nil, err)
	err = os.WriteFile(root+`dir\sub\note.txt`, []byte("from Go"), 0o644)
	chk("write note.txt", err == nil, err)
	fmt.Fprintf(&out, "child: %d failed\n", n)
	os.WriteFile(resultFile, []byte(out.String()), 0o644)
}

func main() {
	if len(os.Args) > 2 && os.Args[1] == "test" {
		fileChecks(rune(os.Args[2][0]))
		return
	}
	drive := fileserver.DriveE
	if len(os.Args) > 1 && len(os.Args[1]) == 1 {
		d, err := fileserver.CharToDrive(rune(os.Args[1][0]))
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		drive = d
	}
	l := fileserver.DriveToChar(drive)
	zr, err := gzip.NewReader(bytes.NewReader(diskImage))
	if err != nil {
		fmt.Println("image:", err)
		os.Exit(1)
	}
	img, _ := io.ReadAll(zr)
	disk := &ramDisk{b: img}
	before, _ := fileserver.Volume(drive)

	srv, err := blockdev.Serve(drive, disk, blockdev.Options{Log: func(s string) { fmt.Println("blockdev:", s) }})
	check("Serve "+blockdev.ServerName(drive), err == nil, err)
	if err != nil {
		os.Exit(1)
	}
	fs, err := blockdev.Mount(drive, "")
	check(fmt.Sprintf("Mount %c: (%s)", l, fs), err == nil, err)
	vi, err := fileserver.Volume(drive)
	check("Volume RAMDISK", err == nil && strings.TrimSpace(vi.Name) == "RAMDISK" && vi.Size > 900000, vi, err)

	// the file checks in another process: this one must keep serving the drive
	os.Remove(resultFile)
	err = proc.Spawn(`goramdisk.exe`, "gosym:nowait test "+string(l))
	check("start the file checks (child process)", err == nil, err)
	// wait for the child's result file (the sleeps let this program's goroutines serve the drive)
	var res []byte
	for i := 0; i < 120; i++ {
		time.Sleep(500 * time.Millisecond)
		if res, err = os.ReadFile(resultFile); err == nil && bytes.Contains(res, []byte("child:")) {
			break
		}
	}
	fmt.Print(string(res))
	check("child: no failed check", err == nil && strings.Contains(string(res), "child: 0 failed"), err)

	err = blockdev.Unmount(drive, fs)
	check(fmt.Sprintf("Unmount %c:", l), err == nil, err)
	after, _ := fileserver.Volume(drive)
	check("the drive's own volume is back", after.UniqueID == before.UniqueID, before, after)
	srv.Stop()
	select {
	case <-srv.Done():
		check("server stopped after the last session", true)
	case <-time.After(10 * time.Second):
		check("server stopped after the last session", false, "still running")
	}
	check("RAM disk holds the new file's data", bytes.Contains(disk.b, []byte("goramdisk goramdisk")), "")
	check("RAM disk holds note.txt", bytes.Contains(disk.b, []byte("from Go")), "")
	fmt.Printf("goramdisk: %d failed\n", fails)
	os.Exit(fails)
}
