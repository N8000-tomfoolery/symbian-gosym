package fileserver

import (
	"testing"

	"gosym/symbian/internal/sys"
)

// These tests need the phone (gosym test --phone); elsewhere they are skipped. They only read, except an
// AddFileSystem of a plugin that does not exist.
func needPhone(t *testing.T) {
	t.Helper()
	if !sys.Supported {
		t.Skip("needs the phone: gosym test --phone")
	}
}

func TestCharToDrive(t *testing.T) {
	for c, want := range map[rune]int{'a': DriveA, 'C': DriveC, 'u': DriveU, 'Z': DriveZ} {
		if d, err := CharToDrive(c); err != nil || d != want {
			t.Errorf("CharToDrive(%q) = %d, %v; want %d", c, d, err, want)
		}
	}
	if _, err := CharToDrive('1'); err == nil {
		t.Error("CharToDrive('1') must fail")
	}
	if DriveToChar(DriveU) != 'U' {
		t.Error("DriveToChar(DriveU) != 'U'")
	}
}

func TestDriveC(t *testing.T) {
	needPhone(t)
	di, err := Drive(DriveC)
	if err != nil {
		t.Fatal(err)
	}
	if di.DriveAtt&DriveAttLocal == 0 || di.DriveAtt&DriveAttRemovable != 0 {
		t.Errorf("C: drive attributes %#x: want local, not removable", di.DriveAtt)
	}
	vi, err := Volume(DriveC)
	if err != nil {
		t.Fatal(err)
	}
	if vi.Size <= 0 || vi.Free < 0 || vi.Free > vi.Size {
		t.Errorf("C: volume %+v", vi)
	}
	t.Logf("C: %+v, %+v", di, vi)
}

func TestFileSystemNames(t *testing.T) {
	needPhone(t)
	for _, d := range []int{DriveC, DriveZ} {
		n, err := FileSystemName(d)
		if err != nil || n == "" {
			t.Errorf("FileSystemName(%c:) = %q, %v", DriveToChar(d), n, err)
		}
		t.Logf("%c: %s", DriveToChar(d), n)
	}
	if n, err := FileSystemName(DriveU); err == nil {
		t.Logf("U: has %q mounted (not an error, but unusual in a test)", n)
	}
}

func TestAddMissingFileSystem(t *testing.T) {
	needPhone(t)
	if err := AddFileSystem("gosymtest-no-such.fsy"); err == nil {
		t.Error("AddFileSystem of a missing plugin must fail")
	} else {
		t.Logf("AddFileSystem(missing): %v", err)
	}
}
