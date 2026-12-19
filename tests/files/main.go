// filetest: Go's file calls on the phone (gosym README "Files"). Prints one line per check and a summary; the exit
// status is the number of failed checks.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	_ "gosym/symbian"
)

var checks, fails int

func check(name string, ok bool, detail ...interface{}) {
	checks++
	if ok {
		fmt.Printf("filetest PASS %s\n", name)
		return
	}
	fails++
	fmt.Printf("filetest FAIL %s: %v\n", name, fmt.Sprint(detail...))
}

func main() {
	root := `C:\Data\gosymfiletest`
	os.RemoveAll(root)

	// MkdirAll and RemoveAll with Symbian's '\' and with '/'
	err := os.MkdirAll(root+`\a\b\c`, 0o755)
	check(`MkdirAll with \`, err == nil, err)
	fi, err := os.Stat(root + `\a\b\c`)
	check(`the deepest folder exists`, err == nil && fi.IsDir(), err)
	err = os.MkdirAll("C:/Data/gosymfiletest/x/y", 0o755)
	check(`MkdirAll with /`, err == nil, err)
	err = os.MkdirAll(root+`\a\b\c`, 0o755)
	check(`MkdirAll of an existing folder`, err == nil, err)
	j := filepath.Join(root, "x", "y", "j.txt")
	err = os.WriteFile(j, []byte("joined"), 0o644)
	check("WriteFile on a filepath.Join path ("+j+")", err == nil, err)

	// ReadAt / WriteAt (pread64 / pwrite64)
	name := root + `\f.bin`
	data := make([]byte, 64<<10)
	for i := range data {
		data[i] = byte(i * 13)
	}
	err = os.WriteFile(name, data, 0o644)
	check("WriteFile 64 KB", err == nil, err)
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	check("OpenFile read-write", err == nil, err)
	if err == nil {
		b := make([]byte, 1000)
		n, err := f.ReadAt(b, 30000)
		check("ReadAt 1000 at 30000", err == nil && n == 1000 && bytes.Equal(b, data[30000:31000]), n, err)
		pos, _ := f.Seek(0, io.SeekCurrent)
		check("ReadAt leaves the file position", pos == 0, pos)
		n, err = f.ReadAt(b, int64(len(data)-10))
		check("ReadAt over the end gives io.EOF and the rest", err == io.EOF && n == 10, n, err)
		_, err = f.WriteAt([]byte("PATCH"), 100)
		check("WriteAt 5 at 100", err == nil, err)
		head := make([]byte, 8)
		_, err = f.Read(head)
		check("Read after WriteAt starts at the old position", err == nil && bytes.Equal(head, data[:8]), err)
		err = f.Sync()
		check("Sync", err == nil, err)
		err = f.Truncate(1234)
		check("Truncate to 1234", err == nil, err)
		f.Close()
		fi, err = os.Stat(name)
		check("size after Truncate", err == nil && fi.Size() == 1234, fi, err)
		got, _ := os.ReadFile(name)
		check("WriteAt data in place", len(got) == 1234 && string(got[100:105]) == "PATCH", len(got))
	}
	err = os.Truncate(name, 10)
	fi, serr := os.Stat(name)
	check("os.Truncate to 10", err == nil && serr == nil && fi.Size() == 10, err, serr)

	// Chtimes (utimensat -> Open C utime): FAT and Symbian keep 2 s steps
	when := time.Date(2020, 6, 15, 12, 30, 0, 0, time.UTC)
	err = os.Chtimes(name, when, when)
	fi, serr = os.Stat(name)
	ok := err == nil && serr == nil && fi.ModTime().Sub(when) <= 2*time.Second && when.Sub(fi.ModTime()) <= 2*time.Second
	check("Chtimes sets the modification time", ok, err, serr, fi)

	err = os.RemoveAll(root)
	check(`RemoveAll of the test folder`, err == nil, err)
	_, err = os.Stat(root)
	check("the test folder is gone", os.IsNotExist(err), err)

	fmt.Printf("filetest: %d checks, %d failed\n", checks, fails)
	os.Exit(fails)
}
