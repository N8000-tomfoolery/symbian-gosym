// Package backup is Symbian's backup operation signal (bafl CBaBackupSessionWrapper::NotifyBackupOperationL):
// programs that observe it (MBackupOperationObserver) close their files when an operation starts and open them again
// when it ends. Use it around work that needs the files on a drive closed, as File manager does before a format.
// The thumbnail server, for one, keeps a database open on every removable drive and closes it only then or when the
// card is pulled out.
//
// Start needs the WriteDeviceData capability (KErrPermissionDenied without it). It does not run a backup. Other observers react too (media harvesting pauses), so keep an operation short. The
// backup server ends the operation when the program that started it exits without End.
package backup

import "gosym/symbian/internal/sys"

// Error is a Symbian error code.
type Error = sys.Error

// TFileLockFlags (MBackupObserver, babackup.h).
const (
	TakeLock            = 0
	ReleaseLockReadOnly = 1 // files may stay open for reading
	ReleaseLockNoAccess = 2 // files must be closed
)

// Operation is a running backup operation, started by Start.
type Operation struct {
	h    uintptr
	flag int
}

// Start signals the start of a backup operation. KErrServerBusy (-16) while one runs already (a real backup or
// another program's); KErrPermissionDenied (-46) without WriteDeviceData.
func Start(flag int) (*Operation, error) {
	h, c := sys.BackupStart(flag)
	if c < 0 {
		return nil, sys.Err("backup start", c)
	}
	return &Operation{h: h, flag: flag}, nil
}

// End signals the end of the operation: the observers open their files again.
func (o *Operation) End() error { return o.finish(false) }

// Abort signals an aborted operation (observers treat it as an end).
func (o *Operation) Abort() error { return o.finish(true) }

func (o *Operation) finish(abort bool) error {
	if o.h == 0 {
		return nil
	}
	c := sys.BackupEnd(o.h, o.flag, abort)
	o.h = 0
	return sys.Err("backup end", c)
}

// Running tells whether a backup operation runs (any program's).
func Running() (bool, error) {
	c := sys.BackupRunning()
	if c < 0 {
		return false, sys.Err("backup running", c)
	}
	return c == 1, nil
}
