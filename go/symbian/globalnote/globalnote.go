// Package globalnote shows S60 global notes and global message queries (CAknGlobalNote, CAknGlobalMsgQuery). The
// Avkon notifier server draws them above every application, so any program can use them: a console program, a
// server, or a UI app running without its window (ui.BackgroundProcess). No capability.
package globalnote

import (
	"context"
	"time"

	"gosym/symbian/internal/sys"
)

// Type is a note type (TAknGlobalNoteType). Each has its own icon and tone.
type Type int

const (
	Information  Type = 1
	Warning      Type = 2
	Confirmation Type = 3
	Error        Type = 4
	Text         Type = 13 // EAknGlobalTextNote: no icon
)

// Tone is a tone of the Avkon sound set (EAvkonSID*), or ToneDefault for the note type's own tone.
type Tone int

const (
	ToneDefault      Tone = 0
	ToneNone         Tone = 1000 // EAvkonSIDNoSound
	ToneConfirmation Tone = 1003
	ToneWarning      Tone = 1004
	ToneError        Tone = 1005
)

// Show shows a note with text and returns at once; the note goes away by itself after a few seconds. The result is
// the note's id for Cancel.
func Show(t Type, text string, tone Tone) (int, error) {
	r := sys.GNoteShow(int(t), int(tone), text)
	if err := sys.Err("global note", r); err != nil {
		return 0, err
	}
	return r, nil
}

// Cancel takes a note off the screen.
func Cancel(id int) error { return sys.Err("global note cancel", sys.GNoteCancel(id)) }

// Softkeys is a softkey pair of a message query.
type Softkeys int

const (
	OK         Softkeys = 0 // OK, (empty)
	OKCancel   Softkeys = 1
	Close      Softkeys = 2 // (empty), Close
	OpenClose  Softkeys = 3
	ShowCancel Softkeys = 4
	ShowExit   Softkeys = 5
)

// Key is the softkey that closed a message query.
type Key int

const (
	KeyOther  Key = 0
	KeyOK     Key = 1
	KeyCancel Key = 2
	KeyClose  Key = 3
	KeyOpen   Key = 4
	KeyShow   Key = 5
	KeyExit   Key = 6
)

// QueryTone is the tone of a message query (CAknQueryDialog::TTone).
type QueryTone int

const (
	QueryNoTone           QueryTone = 0
	QueryConfirmationTone QueryTone = 1003
	QueryWarningTone      QueryTone = 1004
	QueryErrorTone        QueryTone = 1005
)

// MsgQuery shows a message query (a header and a scrolling text) and waits until the user presses a softkey or ctx
// ends (then the query is taken off the screen). Only the calling goroutine waits. The phone shows one global query
// at a time; later ones wait in the notifier's queue.
func MsgQuery(ctx context.Context, header, text string, keys Softkeys, tone QueryTone) (Key, error) {
	q := sys.GQueryStart(header, text, int(keys), int(tone))
	if err := sys.Err("global message query", q); err != nil {
		return KeyOther, err
	}
	defer sys.GQueryFree(q)
	id := sys.GQueryReq(q)
	defer sys.ReqRelease(id)
	done := make(chan struct{})
	defer close(done)
	go func() { // ctx ends: take the query off the screen, which completes the request
		select {
		case <-ctx.Done():
			select {
			case <-done: // already answered (goroutines are cooperative: no switch between check and call)
			default:
				sys.GQueryCancel(q)
			}
		case <-done:
		}
	}()
	res, _ := sys.Await(id, time.Time{})
	if ctx.Err() != nil {
		return KeyOther, ctx.Err()
	}
	if res < 0 && res != -1 && res != -2 { // -1 Cancel, -2 OK are softkey ids, not errors
		if err := sys.Err("global message query", res); err != nil {
			return KeyOther, err
		}
	}
	return Key(sys.GQueryKey(res)), nil
}
