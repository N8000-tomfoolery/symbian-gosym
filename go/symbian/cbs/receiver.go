package cbs

import (
	"time"

	"gosym/symbian/internal/sys"
)

// Options of Open.
type Options struct {
	// Topics are the message identifiers to pass on; nil = all.
	Topics []uint16
	// TSY is the phone module that ETel loads when it has none loaded yet (default "phonetsy", the 5800's).
	TSY string
	// Keep and MaxAge: see Joiner.
	Keep, MaxAge time.Duration
}

// Receiver reads cell broadcast pages from ETel. One per process. Not safe for use by several goroutines at once.
type Receiver struct {
	join Joiner
	req  int // the outstanding receive, -1 = none
	buf  [PageSize]byte
}

// Open starts a receiver. It needs no capability [inferred: ETel's policy for the broadcast requests; verified on
// the 5800 in qembian]. If the modem has no cell broadcast routing set (reception off in the phone's own menu), the
// first receive sets it.
func Open(o Options) (*Receiver, error) {
	tsy := o.TSY
	if tsy == "" {
		tsy = "phonetsy"
	}
	if err := sys.Err("cbs open", sys.CbsOpen(tsy)); err != nil {
		return nil, err
	}
	r := &Receiver{req: -1, join: Joiner{Keep: o.Keep, MaxAge: o.MaxAge}}
	if o.Topics != nil {
		r.join.Topics = map[uint16]bool{}
		for _, t := range o.Topics {
			r.join.Topics[t] = true
		}
	}
	return r, nil
}

// NextPage waits for the next raw page (of any topic) until deadline (zero: no deadline). On a deadline error the
// receive stays outstanding for the next call.
func (r *Receiver) NextPage(deadline time.Time) (Page, error) {
	for {
		if r.req < 0 {
			id := sys.CbsStart()
			if err := sys.Err("cbs receive", id); err != nil {
				return Page{}, err
			}
			r.req = id
		}
		res, err := sys.Await(r.req, deadline)
		if err != nil {
			return Page{}, err
		}
		n, format := sys.CbsTake(r.buf[:])
		sys.ReqRelease(r.req)
		r.req = -1
		if err := sys.Err("cbs receive", res); err != nil {
			return Page{}, err
		}
		if Format(format) == FormatWCDMA {
			return Page{Format: FormatWCDMA}, nil
		}
		p, err := ParsePage(r.buf[:n])
		if err != nil {
			continue // a broken page: wait for the next
		}
		return p, nil
	}
}

// Next waits for the next whole message on the receiver's topics that was not seen before.
func (r *Receiver) Next(deadline time.Time) (Message, error) {
	for {
		p, err := r.NextPage(deadline)
		if err != nil {
			return Message{}, err
		}
		if m, ok := r.join.Add(p, time.Now()); ok {
			return m, nil
		}
	}
}

// Forget makes Next pass a message with this identifier and serial number on again.
func (r *Receiver) Forget(id, serial uint16) { r.join.Forget(id, serial) }

// Close stops the receiver.
func (r *Receiver) Close() error {
	if r.req >= 0 {
		sys.CbsCancel()
		sys.Await(r.req, time.Time{})
		sys.ReqRelease(r.req)
		r.req = -1
	}
	sys.CbsClose()
	return nil
}
