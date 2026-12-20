// Package fileserver is the file server's file system administration (RFs in f32file.h): load and unload a file
// system plugin (.fsy), mount it on a drive, dismount it, the safe-removal notice, and a drive's state. The calls and
// their results are those of RFs; drives are numbers (DriveA = 0 .. DriveZ = 25, TDriveNumber).
//
// Capabilities as in Symbian: AddFileSystem, RemoveFileSystem, MountFileSystem and DismountFileSystem need DiskAdmin;
// the file system plugin itself must have exactly the file server's capabilities.
//
// Native backend only; elsewhere every call fails with KErrNotSupported.
package fileserver

import (
	"fmt"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
)

// Error is a Symbian error code.
type Error = sys.Error

// Drive numbers (TDriveNumber).
const (
	DriveA = 0
	DriveC = 2
	DriveE = 4
	DriveU = 20
	DriveZ = 25
)

// CharToDrive is RFs::CharToDrive: the drive number of a letter (a-z, A-Z).
func CharToDrive(c rune) (int, error) {
	switch {
	case c >= 'a' && c <= 'z':
		return int(c - 'a'), nil
	case c >= 'A' && c <= 'Z':
		return int(c - 'A'), nil
	}
	return 0, &Error{Op: fmt.Sprintf("drive letter %q", c), Code: -6} // KErrArgument
}

// DriveToChar is RFs::DriveToChar.
func DriveToChar(drive int) rune { return rune('A' + drive) }

// AddFileSystem is RFs::AddFileSystem: load a file system plugin (for example "usbipfs.fsy", from \sys\bin).
// KErrAlreadyExists (-11) when it is loaded already.
func AddFileSystem(fileName string) error {
	return sys.Err("AddFileSystem "+fileName, sys.FsAdd(fileName))
}

// RemoveFileSystem is RFs::RemoveFileSystem: unload a file system by its name. KErrInUse (-14) while it is mounted
// or its objects live.
func RemoveFileSystem(name string) error {
	return sys.Err("RemoveFileSystem "+name, sys.FsRemove(name))
}

// MountFileSystem is RFs::MountFileSystem(aFileSystemName, aDrive, aIsSync). sync false gives the drive its own file
// server thread (the drive's calls then do not hold up other drives).
func MountFileSystem(name string, drive int, sync bool) error {
	return sys.Err("MountFileSystem "+name, sys.FsMount(name, drive, sync))
}

// DismountFileSystem is RFs::DismountFileSystem. KErrInUse (-14) while files are open on the drive.
func DismountFileSystem(name string, drive int) error {
	return sys.Err("DismountFileSystem "+name, sys.FsDismount(name, drive))
}

// AddExtension is RFs::AddExtension: load a file server extension (a .fxt, from \sys\bin). KErrAlreadyExists when it
// is loaded already.
func AddExtension(fileName string) error {
	return sys.Err("AddExtension "+fileName, sys.FsExt(0, fileName, 0))
}

// RemoveExtension is RFs::RemoveExtension: unload an extension by its name.
func RemoveExtension(name string) error {
	return sys.Err("RemoveExtension "+name, sys.FsExt(1, name, 0))
}

// MountExtension is RFs::MountExtension: add a secondary extension to the file system mounted on drive.
func MountExtension(name string, drive int) error {
	return sys.Err("MountExtension "+name, sys.FsExt(2, name, drive))
}

// DismountExtension is RFs::DismountExtension.
func DismountExtension(name string, drive int) error {
	return sys.Err("DismountExtension "+name, sys.FsExt(3, name, drive))
}

// OpenFile is a file open in the file server (TOpenFileScan).
type OpenFile struct {
	Thread string // the full name of the thread that opened it ("process[uid]0001::Main")
	Name   string // the file's path, without a drive letter (the file server gives none)
}

// OpenFiles lists the files open in the file server (TOpenFileScan), with the thread that opened each. Use it to
// find who keeps a drive busy (a dismount that answers KErrInUse). Directories (RDir) are not listed.
func OpenFiles() ([]OpenFile, error) {
	s, c := sys.FsOpenFiles()
	if c < 0 {
		return nil, sys.Err("OpenFiles", c)
	}
	var l []OpenFile
	for _, line := range strings.Split(s, "\n") {
		if t, n, ok := strings.Cut(line, "\t"); ok {
			l = append(l, OpenFile{Thread: t, Name: n})
		}
	}
	return l, nil
}

// ExtensionName is RFs::ExtensionName: the extension at position pos on drive (0: the primary extension).
// KErrNotFound (-1) when there is none.
func ExtensionName(drive, pos int) (string, error) {
	n, c := sys.FsExtName(drive, pos)
	return n, sys.Err("ExtensionName", c)
}

// MountFileSystemWithExtension is RFs::MountFileSystem(aFileSystemName, aExtensionName, aDrive, aIsSync): the file
// system with a primary extension between it and the media (the extension serves the media's reads and writes).
func MountFileSystemWithExtension(name, extension string, drive int, sync bool) error {
	return sys.Err("MountFileSystem "+name+" with "+extension, sys.FsMountExt(name, extension, drive, sync))
}

// FinaliseMode is RFs::TFinaliseDrvMode.
type FinaliseMode int

const (
	FinalRW FinaliseMode = 0 // EFinal_RW: stays writable; "not finalised" again after the next write
	FinalRO FinaliseMode = 1 // EFinal_RO: read-only after the finalisation
)

// FinaliseDrive is RFs::FinaliseDrive: bring the drive's file system to a consistent state on the media (for FAT:
// the clean-shutdown flag) before a removable medium goes away. Do it before a dismount: a plain dismount leaves the
// volume marked dirty.
func FinaliseDrive(drive int, mode FinaliseMode) error {
	return sys.Err("FinaliseDrive", sys.FsFinalise(drive, int(mode)))
}

// FinaliseDrives is RFs::FinaliseDrives: FinaliseDrive for every drive (as before a power-down).
func FinaliseDrives() error { return sys.Err("FinaliseDrives", sys.FsFinalise(-1, 0)) }

// RemountFlags are the flags of RFs::RemountDrive, passed to the media driver.
type RemountFlags uint32

// RemountForceMediaChange (KMediaRemountForceMediaChange) makes the local media subsystem force a media change on
// the drive's socket, as a removal and insert of the medium do: a memory card is powered up and started again.
const RemountForceMediaChange RemountFlags = 1

// RemountDrive is RFs::RemountDrive without mount information: the file server remounts the drive and passes flags to
// the media driver. Needs DiskAdmin. With RemountForceMediaChange the call can return KErrNotReady (-18) while the
// medium restarts: check the result with Volume.
func RemountDrive(drive int, flags RemountFlags) error {
	return sys.Err("RemountDrive", sys.FsRemount(drive, int(flags)))
}

// DismountMode is TNotifyDismountMode.
type DismountMode int

const (
	DismountRegisterClient DismountMode = 1 // EFsDismountRegisterClient: be told before a dismount
	DismountNotifyClients  DismountMode = 2 // EFsDismountNotifyClients: ask the registered clients, then dismount
	DismountForceDismount  DismountMode = 3 // EFsDismountForceDismount: dismount now, open files fail
)

// NotifyDismount is RFs::NotifyDismount and its completion, waited for at most timeout (0: no limit; on the limit
// RFs::NotifyDismountCancel and KErrTimedOut, -33). With DismountNotifyClients it completes once the registered
// clients have answered, as for a removed memory card.
func NotifyDismount(drive int, mode DismountMode, timeout time.Duration) error {
	return sys.Err("NotifyDismount", sys.FsNotifyDismount(drive, int(mode), int(timeout/time.Millisecond)))
}

// FileSystemName is RFs::FileSystemName: the name of the file system mounted on drive. KErrNotFound (-1) when none
// is mounted.
func FileSystemName(drive int) (string, error) {
	n, code := sys.FsName(drive)
	return n, sys.Err("FileSystemName", code)
}

// Drive attributes (KDriveAtt*) and media attributes (KMediaAtt*), as in e32const.h.
const (
	DriveAttLocal     = 0x01
	DriveAttRom       = 0x02
	DriveAttSubsted   = 0x08
	DriveAttInternal  = 0x10
	DriveAttRemovable = 0x20
	DriveAttRemote    = 0x40

	MediaAttWriteProtected = 0x08
)

// DriveInfo is TDriveInfo.
type DriveInfo struct {
	Type     int // TMediaType (0 EMediaNotPresent, 1 EMediaUnknown, ...)
	DriveAtt uint32
	MediaAtt uint32
}

// Drive is RFs::Drive.
func Drive(drive int) (DriveInfo, error) {
	t, d, m, code := sys.FsDrive(drive)
	return DriveInfo{Type: t, DriveAtt: uint32(d), MediaAtt: uint32(m)}, sys.Err("Drive", code)
}

// VolumeInfo is TVolumeInfo (the parts that a program reads).
type VolumeInfo struct {
	Name     string
	UniqueID uint32
	Size     int64
	Free     int64
}

// Volume is RFs::Volume. KErrNotReady (-18) without media.
func Volume(drive int) (VolumeInfo, error) {
	name, size, free, uid, code := sys.FsVolume(drive)
	return VolumeInfo{Name: name, UniqueID: uid, Size: size, Free: free}, sys.Err("Volume", code)
}
