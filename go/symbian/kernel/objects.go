package kernel

// Kernel objects by name: find an object in its container, read its name, rename it (DObjectCon::OpenByFullName,
// DObject::FullName, DObject::SetName). A driver can take over a logical device's name this way: rename the device
// that has it, then rename one of its own kdevices to that name (README "Kernel objects by name").

// Container is a kernel object container (TObjectType). 9.4 has EThread..ECondVar.
type Container int

const (
	EThread Container = iota
	EProcess
	EChunk
	ELibrary
	ESemaphore
	EMutex
	ETimer
	EServer
	ESession
	ELogicalDevice
	EPhysicalDevice
	ELogicalChannel
	EChangeNotifier
	EUndertaker
	EMsgQueue
	EPropertyRef
	ECondVar
)

// OpenObject finds the object of container c whose full name is fullName (case-insensitive; a logical or physical
// device's full name is its name) and opens a reference to it: give it back with Release. KErrNotFound when there
// is none.
func OpenObject(c Container, fullName string) (uint32, error) {
	if c < EThread || c > ECondVar || fullName == "" || len(fullName) > 256 {
		return 0, Error(KErrArgument)
	}
	for _, ch := range fullName { // OpenByFullName matches patterns: only exact names here
		if ch == '*' || ch == '?' {
			return 0, Error(KErrArgument)
		}
	}
	obj, r := objOpen(int(c), fullName)
	if r != KErrNone {
		return 0, Error(r)
	}
	return obj, nil
}

// ObjectFullName is the full name of an object from OpenObject or a handle argument (DObject::FullName).
func ObjectFullName(obj uint32) string { return objName(obj) }

// SetObjectName renames an object (DObject::SetName; Kern::ValidateName rules: no '*', '?', ':'). The kernel does not
// keep names unique: a lookup by name finds the first match, so free a name before another object takes it.
func SetObjectName(obj uint32, name string) error {
	if obj == 0 || name == "" || len(name) > 80 {
		return Error(KErrArgument)
	}
	if r := objSetName(obj, name); r != KErrNone {
		return Error(r)
	}
	return nil
}

// FullName is the client thread's full name ("process[uid]0001::thread").
func (t *Thread) FullName() string {
	kind, h, ok := t.handle()
	if !ok {
		return ""
	}
	return clientName(kind, h)
}

// DeleteProperty deletes Publish and Subscribe property category/key from the kernel side (RPropertyRef::Delete
// without a process: no owner check). Use it for a property whose defining process has died, so that a new instance
// can define it again. KErrNotFound when it is not defined.
func DeleteProperty(category, key uint32) error {
	if r := propDelete(category, key); r != KErrNone {
		return Error(r)
	}
	return nil
}
