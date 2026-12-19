// Package blockdev puts Symbian's own file systems (Nokia's FAT) on a block device that a Go program serves: an
// image file, a USB stick over the network, anything with ReadAt/WriteAt (README "Block devices").
//
// The C++ part is gosym's file server extension goblk.fxt (runtime/fs/goblk.cpp, built by `gosym bridge goblk`,
// installed in \sys\bin with exactly the file server's capabilities). Mounted under a drive's file system, it
// serves the drive's reads and writes from the IPC server "goblk.<letter>" that Serve runs in this program:
//
//	efile.exe -> ELocal.fsy (FAT) -> goblk.fxt -> IPC "goblk.E" -> Serve -> Device
//
// Mount and Unmount do the file server side (they need DiskAdmin). They may run in the same program as Serve: the
// file server calls run off the Go thread (gosym/symbian/fileserver), so the server keeps answering meanwhile.
//
// A program must not use files on a drive it serves itself: Go's file calls (os) run on the program's one Go thread,
// and the file server's call back to Serve would wait for that thread (a deadlock). Use the drive from another
// process (examples/goramdisk starts itself as a child for its file checks).
//
// The drive must have a local drive (a letter mapped at boot, such as E:, the memory card slot): the file system
// reads the drive's description from it. Native backend only; elsewhere every call fails with KErrNotSupported.
package blockdev

import (
	"encoding/binary"
	"errors"
	"fmt"
	"gosym/symbian/backup"
	"sync"
	"time"

	"gosym/symbian/fileserver"
	"gosym/symbian/internal/sys"
	"gosym/symbian/ipc"
)

// Error is a Symbian error code.
type Error = sys.Error

// Device is a block device. Offsets and lengths are bytes, multiples of the sector size as the file system uses them.
type Device interface {
	Size() int64
	ReadAt(p []byte, off int64) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Flush() error
}

// Options of Serve.
type Options struct {
	ReadOnly   bool                  // the drive is write-protected
	SectorSize int                   // bytes; 0: 512
	Allow      func(sid uint32) bool // other clients besides the file server and this program (for example a mount tool)
	Log        func(string)          // nil: no log
}

// The extension, as the file server knows it.
const (
	ExtensionFile = "goblk.fxt"
	ExtensionName = "GoBlk"
)

const (
	opCaps     = 1
	opRead     = 2
	opWrite    = 3
	opFlush    = 4
	opShutdown = 5

	efileSID = 0x100039e3 // the file server

	kErrNotFound      = -1
	kErrNotSupported  = -5
	kErrArgument      = -6
	kErrAlreadyExists = -11
	kErrInUse         = -14
	kErrNotReady      = -18
	kErrEof           = -25
	kErrPermission    = -46
	maxTransfer       = 256 << 10
)

// ServerName is the IPC server of drive's block device ("goblk.E").
func ServerName(drive int) string { return "goblk." + string(fileserver.DriveToChar(drive)) }

// Server serves one drive's block device.
type Server struct {
	drive int
	dev   Device
	opt   Options
	srv   *ipc.Server
	done  chan struct{}

	mu       sync.Mutex
	stopping bool
	sessions int
	Stats    Stats
}

// Stats counts the requests served.
type Stats struct{ Reads, Writes, BytesRead, BytesWritten int64 }

// Serve starts the block device server of drive. It runs until Stop (or a shutdown request from an allowed client)
// and then until the last session has closed: the file system writes its final state through the extension until
// the file server deletes the extension's drive object.
func Serve(drive int, dev Device, opt Options) (*Server, error) {
	if opt.SectorSize == 0 {
		opt.SectorSize = 512
	}
	srv, err := ipc.ServeSharing(ServerName(drive), ipc.SharableSessions)
	if err != nil {
		return nil, err
	}
	s := &Server{drive: drive, dev: dev, opt: opt, srv: srv, done: make(chan struct{})}
	go s.loop()
	return s, nil
}

// Done is closed when the server has stopped.
func (s *Server) Done() <-chan struct{} { return s.done }

// Stop stops the server once the last session has closed (at once when none is open).
func (s *Server) Stop() {
	s.mu.Lock()
	s.stopping = true
	idle := s.sessions == 0
	s.mu.Unlock()
	if idle {
		s.finish()
	}
}

func (s *Server) finish() {
	select {
	case <-s.done:
		return
	default:
	}
	s.dev.Flush()
	s.logf("%s stopped: %d reads (%d bytes), %d writes (%d bytes)", ServerName(s.drive), s.Stats.Reads,
		s.Stats.BytesRead, s.Stats.Writes, s.Stats.BytesWritten)
	close(s.done)
}

func (s *Server) logf(f string, a ...interface{}) {
	if s.opt.Log != nil {
		s.opt.Log(fmt.Sprintf(f, a...))
	}
}

func (s *Server) allowed(sid uint32) bool {
	return sid == efileSID || sid == sys.OwnSID() || (s.opt.Allow != nil && s.opt.Allow(sid))
}

func (s *Server) loop() {
	for ev := range s.srv.Events() {
		switch ev.Kind {
		case ipc.Opened:
			s.mu.Lock()
			s.sessions++
			s.mu.Unlock()
			continue
		case ipc.Closed:
			s.mu.Lock()
			s.sessions--
			last := s.stopping && s.sessions <= 0
			s.mu.Unlock()
			if last {
				s.finish()
				return
			}
			continue
		}
		m := ev.Msg
		if !s.allowed(m.ClientSID()) {
			m.Complete(kErrPermission)
			continue
		}
		m.Complete(s.handle(m))
	}
}

func (s *Server) handle(m *ipc.Message) int {
	size := s.dev.Size()
	switch m.Function {
	case opCaps:
		b := make([]byte, 16)
		binary.LittleEndian.PutUint64(b, uint64(size))
		binary.LittleEndian.PutUint32(b[8:], uint32(s.opt.SectorSize))
		if s.opt.ReadOnly {
			binary.LittleEndian.PutUint32(b[12:], 1)
		}
		if m.Write(0, b) != nil {
			return kErrArgument
		}
		return 0
	case opRead:
		pos := int64(uint32(m.Int(0))) | int64(m.Int(1))<<32
		n := m.Int(2)
		if n < 0 || n > maxTransfer || pos < 0 {
			return kErrArgument
		}
		if pos >= size {
			return kErrEof
		}
		if pos+int64(n) > size {
			n = int(size - pos)
		}
		b := make([]byte, n)
		got, err := s.dev.ReadAt(b, pos)
		if err != nil && got != n {
			s.logf("read %d at %d: %v", n, pos, err)
			return kErrNotReady
		}
		if m.Write(3, b[:got]) != nil {
			return kErrArgument
		}
		s.Stats.Reads++
		s.Stats.BytesRead += int64(got)
		return got
	case opWrite:
		if s.opt.ReadOnly {
			return -6 // KErrArgument: the extension reports the drive write-protected; a write should not come
		}
		pos := int64(uint32(m.Int(0))) | int64(m.Int(1))<<32
		b, err := m.Read(2)
		if err != nil || pos < 0 || pos+int64(len(b)) > size {
			return kErrArgument
		}
		if _, err := s.dev.WriteAt(b, pos); err != nil {
			s.logf("write %d at %d: %v", len(b), pos, err)
			return kErrNotReady
		}
		s.Stats.Writes++
		s.Stats.BytesWritten += int64(len(b))
		return 0
	case opFlush:
		if s.dev.Flush() != nil {
			return kErrNotReady
		}
		return 0
	case opShutdown:
		s.mu.Lock()
		s.stopping = true
		s.mu.Unlock()
		s.dev.Flush()
		return 0 // the caller's own session is still open: the server stops when it closes
	}
	return kErrNotSupported
}

// Shutdown asks the server of drive in another program to stop (once its last session has closed).
func Shutdown(drive int) error {
	c, err := ipc.Connect(ServerName(drive), ipc.Version{Major: 1}, 2)
	if err != nil {
		return err
	}
	defer c.Close()
	r, err := c.Call(opShutdown)
	if err != nil {
		return err
	}
	return sys.Err("blockdev shutdown", r.Code)
}

func code(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return -2
	}
	return 0
}

// dismount takes the file system off drive, with the client notice when files are open (as for a removed memory
// card: the clients close their files).
func dismount(fs string, drive int) error {
	err := fileserver.DismountFileSystem(fs, drive)
	if code(err) == kErrInUse {
		fileserver.NotifyDismount(drive, fileserver.DismountNotifyClients, 10*time.Second)
		if _, e := fileserver.FileSystemName(drive); code(e) == kErrNotFound {
			return nil
		}
	}
	return err
}

// Mounted tells whether drive's file system runs on a block device (its primary extension is goblk.fxt's).
func Mounted(drive int) bool {
	n, err := fileserver.ExtensionName(drive, 0)
	return err == nil && n == ExtensionName
}

// Mount puts file system fs (for example "Fat"; "" for the one mounted on drive now) on drive's block device: the
// drive's current file system is dismounted, then mounted again with the extension. The block device server of
// drive must run (Serve, here or in another program). It returns the file system's name for Unmount.
func Mount(drive int, fs string) (string, error) {
	// the block device server must answer before the drive loses its file system: a mount without it would leave
	// the drive without one
	c, err := ipc.Connect(ServerName(drive), ipc.Version{Major: 1}, 1)
	if err != nil {
		return fs, err
	}
	c.Close()
	if Mounted(drive) {
		return fs, &Error{Op: "blockdev mount: already mounted", Code: kErrAlreadyExists}
	}
	cur, err := fileserver.FileSystemName(drive)
	if fs == "" {
		if err != nil {
			return "", err
		}
		fs = cur
	}
	if err == nil {
		if err := dismount(cur, drive); err != nil {
			return fs, err
		}
	}
	if err := fileserver.AddExtension(ExtensionFile); err != nil && code(err) != kErrAlreadyExists {
		return fs, err
	}
	return fs, fileserver.MountFileSystemWithExtension(fs, ExtensionName, drive, false)
}

// Unmount takes the block device off drive and mounts file system fs on the drive's own media again. Before the
// dismount the drive is finalised (FAT's clean-shutdown flag); when clients keep files open (the thumbnail
// server's database), it dismounts with the client notice, mounts once more and finalises at once. The extension is
// unloaded when no drive uses it any more. The block device server keeps running: Stop or Shutdown it.
func Unmount(drive int, fs string) error { return unmount(drive, fs, true) }

// Release takes the block device off drive like Unmount, but leaves the drive without a file system: for a drive
// letter that has no media of its own (a plain mount there would find none, or another drive's media).
func Release(drive int, fs string) error { return unmount(drive, fs, false) }

func unmount(drive int, fs string, remount bool) error {
	if !Mounted(drive) {
		return &Error{Op: "blockdev unmount: the drive does not run on a block device", Code: kErrNotFound}
	}
	// A backup operation asks the programs that keep files open on removable drives to close them (the thumbnail
	// server keeps its database open on every removable drive and ignores the dismount notice). It ends after the
	// dismount; when another operation runs or the program lacks WriteDeviceData, the release goes on without it
	// (and such a store keeps the dismounted drive's objects until the thumbnail server closes it).
	if op, err := backup.Start(backup.ReleaseLockNoAccess); err == nil {
		defer op.End()
	}
	fin := fileserver.FinaliseDrive(drive, fileserver.FinalRW)
	for i := 0; i < 20 && code(fin) == kErrInUse; i++ { // the observers close their files asynchronously
		time.Sleep(250 * time.Millisecond)
		fin = fileserver.FinaliseDrive(drive, fileserver.FinalRW)
	}
	if err := dismount(fs, drive); err != nil {
		return err
	}
	if code(fin) == kErrInUse {
		if err := fileserver.MountFileSystemWithExtension(fs, ExtensionName, drive, false); err == nil {
			fileserver.FinaliseDrive(drive, fileserver.FinalRW)
			if err := dismount(fs, drive); err != nil {
				return err
			}
		}
	}
	var err error
	if remount {
		err = fileserver.MountFileSystem(fs, drive, false)
	}
	fileserver.RemoveExtension(ExtensionName) // KErrInUse while a drive object lives: it stays loaded
	return err
}
