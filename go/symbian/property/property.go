// Package property is Symbian Publish & Subscribe (RProperty) for gosym programs: small values in a category
// (a UID) and key that any process can read and watch. A program may define properties in its own category
// (its SID = UID3, Own()) without a capability; other categories need the definer's permission.
//
// Native backend only; elsewhere every call fails with KErrNotSupported.
package property

import (
	"time"

	"gosym/symbian/internal/sys"
)

// Error is a Symbian error code.
type Error = sys.Error

// Kind is the type of a property.
type Kind int

const (
	Int        Kind = 0 // 32-bit integer
	Bytes      Kind = 1 // byte array, up to 512 bytes
	LargeBytes Kind = 2 // byte array, up to 65536 bytes
)

// Own returns this program's category (its SID).
func Own() uint32 { return sys.OwnSID() }

// Define creates a property in category cat (normally Own()). public: any process may read it (else only this
// one). Only this process may write it. Defining an existing property is not an error.
func Define(cat, key uint32, kind Kind, public bool) error {
	read := 1
	if public {
		read = 0
	}
	return sys.Err("define property", sys.PropDefine(cat, key, int(kind), read))
}

// Delete removes a property that this process defined.
func Delete(cat, key uint32) error { return sys.Err("delete property", sys.PropDelete(cat, key)) }

// SetInt sets an Int property.
func SetInt(cat, key uint32, v int) error {
	return sys.Err("set property", sys.PropSetInt(cat, key, v))
}

// GetInt reads an Int property.
func GetInt(cat, key uint32) (int, error) {
	v, r := sys.PropGetInt(cat, key)
	return v, sys.Err("get property", r)
}

// SetBytes sets a Bytes or LargeBytes property.
func SetBytes(cat, key uint32, b []byte) error {
	return sys.Err("set property", sys.PropSetBytes(cat, key, b))
}

// GetBytes reads a byte-array property of at most max bytes.
func GetBytes(cat, key uint32, max int) ([]byte, error) {
	buf := make([]byte, max)
	n := sys.PropGetBytes(cat, key, buf)
	if n < 0 {
		return nil, sys.Err("get property", n)
	}
	return buf[:n], nil
}

// A Watcher waits for changes of one property.
type Watcher struct {
	h, req int
}

// Watch attaches to a property for change notifications.
func Watch(cat, key uint32) (*Watcher, error) {
	h := sys.PropAttach(cat, key)
	if h < 0 {
		return nil, sys.Err("watch property", h)
	}
	return &Watcher{h: h, req: -1}, nil
}

// Wait blocks (letting other goroutines run) until the property changes after the call, or the deadline passes
// (zero: no deadline). Read the new value with GetInt or GetBytes.
func (w *Watcher) Wait(deadline time.Time) error {
	if w.req < 0 {
		w.req = sys.PropSubscribe(w.h)
		if w.req < 0 {
			r := w.req
			w.req = -1
			return sys.Err("subscribe property", r)
		}
	}
	r, err := sys.Await(w.req, deadline)
	if err != nil {
		return err // the subscription stays; the next Wait continues it
	}
	sys.ReqRelease(w.req)
	w.req = -1
	return sys.Err("subscribe property", r)
}

// Close ends the watch.
func (w *Watcher) Close() {
	if w.req >= 0 {
		sys.ReqCancel(w.req)
		sys.Await(w.req, time.Time{})
		sys.ReqRelease(w.req)
		w.req = -1
	}
	sys.PropClose(w.h)
}
