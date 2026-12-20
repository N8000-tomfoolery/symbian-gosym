//go:build gosym_native

// Package sys is the one cgo package of gosym/symbian: thin wrappers around gosym/runtime/symrt.cpp. The public
// packages (property, ipc, metrics) are pure Go on top of it.
package sys

/*
int gs_req_poll(int id);
int gs_req_outlen(int id, int i);
void gs_req_release(int id);
void gs_req_cancel(int id);
unsigned gs_own_sid(void);
int gs_prop_define(unsigned cat, unsigned key, int type, int read);
int gs_prop_delete(unsigned cat, unsigned key);
int gs_prop_set_int(unsigned cat, unsigned key, int v);
int gs_prop_get_int(unsigned cat, unsigned key, int *v);
int gs_prop_set_bytes(unsigned cat, unsigned key, const void *p, int len);
int gs_prop_get_bytes(unsigned cat, unsigned key, void *p, int max);
int gs_prop_attach(unsigned cat, unsigned key);
int gs_prop_subscribe(int h);
void gs_prop_close(int h);
int gs_srv_start(const char *name, int len);
int gs_srv_start_sharing(const char *name, int len, int sharing);
int gs_srv_next(int id, int *session, int *fn, int *slot);
int gs_msg_int(int s, int i);
int gs_msg_deslen(int s, int i);
int gs_msg_desmax(int s, int i);
int gs_msg_read(int s, int i, void *buf, int max, int off);
int gs_msg_write(int s, int i, const void *buf, int len, int off);
int gs_msg_write_int(int s, int i, int v);
unsigned gs_msg_client_sid(int s);
int gs_msg_has_cap(int s, int cap);
void gs_msg_complete(int s, int code);
void gs_msg_drop(int s);
int gs_ses_connect(const char *name, int len, int major, int minor, int build, int slots);
void gs_ses_close(int h);
int gs_ses_call(int h, int fn, const int *kind, const int *val, const unsigned *ptr, const int *len);
int gs_proc_start(const char *exe, int elen, const char *args, int alen);
int gs_proc_kill(const char *pat, int plen, int reason);
int gs_proc_spawn(const char *exe, int elen, const char *args, int alen);
int gs_proc_run(const char *exe, int elen, const char *args, int alen, int *type, int *reason);
void *gs_backup_start(int flag, int *err);
int gs_backup_end(void *op, int flag, int abort);
int gs_backup_running(void);
int gs_fs_start(int op, const char *name, int len, const char *ext, int extLen, int drive, int a, int b, char *out,
                int outMax, long long *sizes, unsigned *uid, int *ints);
int gs_proc_find(const char *pat, int plen, char *out, int max);
void gs_proc_rendezvous(int err);
int gs_proc_rec_size(void);
unsigned gs_wakeups(void);
unsigned gs_own_pid(void);
int gs_proc_list(void *buf, int max);
int gs_ui_call(int op, int a, const void *p, int len, void *out, int outmax);
int gs_ui_poll(int id);
void gs_ui_release(int id);
int gs_ui_next(int *kind, int *id, int *index);
int gs_cbs_open(const char *tsy, int len);
int gs_cbs_start(void);
int gs_cbs_take(void *out, int max, int *format);
void gs_cbs_cancel(void);
void gs_cbs_close(void);
int gs_vibra_start(int ms, int intensity);
int gs_vibra_stop(void);
int gs_vibra_enabled(void);
int gs_light(int target, int mode, int duration, int intensity, int onMs, int offMs);
int gs_snd_settings(int volume, int priority, int pref);
int gs_snd_tone(int f1, int f2, int us, int repeats, int silenceUs);
int gs_snd_file(const char *path, int len, int repeats, int silenceUs);
int gs_snd_data(const void *data, int len, int repeats, int silenceUs);
int gs_snd_state(int *result);
void gs_snd_stop(void);
int gs_tel_open(void);
int gs_tel_start(int s);
int gs_tel_take(int s, int *w, void *buf, int max);
void gs_tel_cancel(int s);
int gs_gnote_show(int type, int tone, const char *text, int len);
int gs_gnote_cancel(int id);
int gs_gquery_start(const char *h, int hl, const char *t, int tl, int softkeys, int tone);
int gs_gquery_req(int q);
void gs_gquery_cancel(int q);
void gs_gquery_free(int q);
int gs_gquery_key(int cmd);
int gs_ui_background(void);
int gs_ws_wake(int idle_s);
int gs_ws_screen(int *w, int *h);
int gs_ws_shot(void *buf, int max, int *w, int *h);
int gs_ws_raw(int kind, int a, int b);
int gs_ws_char(int code);
int gs_ws_focus(void);
int gs_ws_groups(int *ids, int max);
int gs_ws_group_name(int id, char *out, int max);
int gs_app_list(char *out, int max);
int gs_app_start(unsigned uid, const char *args, int len);
int gs_app_task(unsigned uid, int op);
int gs_und_rec_size(void);
int gs_und_open(void);
int gs_und_start(void);
int gs_und_take(void *out, int max);
void gs_und_cancel(void);
void gs_und_close(void);
int gs_cm_open(void);
int gs_cm_watch(void);
int gs_cm_next(unsigned *out);
unsigned gs_cm_dropped(void);
int gs_cm_count(void);
int gs_cm_info(unsigned index, unsigned *id, unsigned *subs);
int gs_cm_get(int kind, unsigned conn, unsigned sub, unsigned attr);
int gs_cm_take(int *v, void *buf, int max);
int gs_cm_set_uint(unsigned conn, unsigned sub, unsigned attr, unsigned v);
void gs_cm_cancel(void);
void gs_cm_close(void);
*/
import "C"

import (
	"time"
	"unsafe"
)

// Supported is true when the Symbian services are there (a gosym native build).
const Supported = true

func cstr(s string) (*C.char, C.int) {
	if len(s) == 0 {
		return nil, 0
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(s))), C.int(len(s))
}

func ptr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

func ReqPoll(id int) int             { return int(C.gs_req_poll(C.int(id))) }
func ReqOutLen(id, i int) int        { return int(C.gs_req_outlen(C.int(id), C.int(i))) }
func ReqRelease(id int)              { C.gs_req_release(C.int(id)) }
func ReqCancel(id int)               { C.gs_req_cancel(C.int(id)) }
func OwnSID() uint32                 { return uint32(C.gs_own_sid()) }
func PropDelete(cat, key uint32) int { return int(C.gs_prop_delete(C.uint(cat), C.uint(key))) }

func PropDefine(cat, key uint32, typ, read int) int {
	return int(C.gs_prop_define(C.uint(cat), C.uint(key), C.int(typ), C.int(read)))
}
func PropSetInt(cat, key uint32, v int) int {
	return int(C.gs_prop_set_int(C.uint(cat), C.uint(key), C.int(v)))
}
func PropGetInt(cat, key uint32) (int, int) {
	var v C.int
	r := C.gs_prop_get_int(C.uint(cat), C.uint(key), &v)
	return int(v), int(r)
}
func PropSetBytes(cat, key uint32, b []byte) int {
	return int(C.gs_prop_set_bytes(C.uint(cat), C.uint(key), ptr(b), C.int(len(b))))
}
func PropGetBytes(cat, key uint32, buf []byte) int {
	return int(C.gs_prop_get_bytes(C.uint(cat), C.uint(key), ptr(buf), C.int(len(buf))))
}
func PropAttach(cat, key uint32) int { return int(C.gs_prop_attach(C.uint(cat), C.uint(key))) }
func PropSubscribe(h int) int        { return int(C.gs_prop_subscribe(C.int(h))) }
func PropClose(h int)                { C.gs_prop_close(C.int(h)) }

func SrvStart(name string) int {
	p, n := cstr(name)
	return int(C.gs_srv_start(p, n))
}

func SrvStartSharing(name string, sharing int) int {
	p, n := cstr(name)
	return int(C.gs_srv_start_sharing(p, n, C.int(sharing)))
}

// SrvNext returns (1, session, fn, slot) for an event, 0 when none is queued, or an error code.
func SrvNext(id int) (r, session, fn, slot int) {
	var s, f, sl C.int
	r = int(C.gs_srv_next(C.int(id), &s, &f, &sl))
	return r, int(s), int(f), int(sl)
}

func MsgInt(s, i int) int    { return int(C.gs_msg_int(C.int(s), C.int(i))) }
func MsgDesLen(s, i int) int { return int(C.gs_msg_deslen(C.int(s), C.int(i))) }
func MsgDesMax(s, i int) int { return int(C.gs_msg_desmax(C.int(s), C.int(i))) }
func MsgRead(s, i int, buf []byte, off int) int {
	return int(C.gs_msg_read(C.int(s), C.int(i), ptr(buf), C.int(len(buf)), C.int(off)))
}
func MsgWrite(s, i int, b []byte, off int) int {
	var z byte
	p := ptr(b)
	if p == nil {
		p = unsafe.Pointer(&z)
	}
	return int(C.gs_msg_write(C.int(s), C.int(i), p, C.int(len(b)), C.int(off)))
}
func MsgWriteInt(s, i, v int) int { return int(C.gs_msg_write_int(C.int(s), C.int(i), C.int(v))) }
func MsgClientSID(s int) uint32   { return uint32(C.gs_msg_client_sid(C.int(s))) }
func MsgHasCap(s, c int) bool     { return C.gs_msg_has_cap(C.int(s), C.int(c)) != 0 }
func MsgComplete(s, code int)     { C.gs_msg_complete(C.int(s), C.int(code)) }
func MsgDrop(s int)               { C.gs_msg_drop(C.int(s)) }
func SesClose(h int)              { C.gs_ses_close(C.int(h)) }
func ProcRendezvous(err int)      { C.gs_proc_rendezvous(C.int(err)) }
func Wakeups() uint32             { return uint32(C.gs_wakeups()) }
func ProcRecSize() int            { return int(C.gs_proc_rec_size()) }
func OwnPID() uint32              { return uint32(C.gs_own_pid()) }

// ProcList fills buf with records of gosym programs (layout: TGsProcRec in symrt.cpp) and returns how many there
// are (may be more than fit), or an error code.
func ProcList(buf []byte, max int) int { return int(C.gs_proc_list(ptr(buf), C.int(max))) }

func SesConnect(name string, major, minor, build, slots int) int {
	p, n := cstr(name)
	return int(C.gs_ses_connect(p, n, C.int(major), C.int(minor), C.int(build), C.int(slots)))
}

// SesCall starts an asynchronous SendReceive. The caller keeps args (and their buffers) alive until the request
// is released.
func SesCall(h, fn int, args *[4]Arg) int {
	var kind, val, ln [4]C.int
	var p [4]C.uint
	for i, a := range args {
		kind[i], val[i] = C.int(a.Kind), C.int(a.Val)
		if len(a.Buf) > 0 {
			p[i], ln[i] = C.uint(uintptr(unsafe.Pointer(&a.Buf[0]))), C.int(len(a.Buf))
		}
		if a.Kind == ArgOut {
			ln[i] = C.int(cap(a.Buf))
			if cap(a.Buf) > 0 {
				p[i] = C.uint(uintptr(unsafe.Pointer(&a.Buf[:1][0])))
			}
		}
	}
	return int(C.gs_ses_call(C.int(h), C.int(fn), &kind[0], &val[0], &p[0], &ln[0]))
}

func ProcStart(exe, args string) int {
	e, en := cstr(exe)
	a, an := cstr(args)
	return int(C.gs_proc_start(e, en, a, an))
}

// UICall queues a call to the Avkon UI (runtime/uiglue.cpp) and returns a call id for UIPoll. A text result goes to
// out (UIPoll then gives its length). The caller keeps b and out alive until the call is done.
func UICall(op, a int, b, out []byte) int {
	return int(C.gs_ui_call(C.int(op), C.int(a), ptr(b), C.int(len(b)), ptr(out), C.int(len(out))))
}
func UIPoll(id int) int { return int(C.gs_ui_poll(C.int(id))) }
func UIRelease(id int)  { C.gs_ui_release(C.int(id)) }

// UINext returns (1, kind, id, index) for a queued UI event, 0 when none is queued, or an error code.
func UINext() (r, kind, id, index int) {
	var k, i, x C.int
	r = int(C.gs_ui_next(&k, &i, &x))
	return r, int(k), int(i), int(x)
}

// Cell broadcast (runtime/cbsglue.cpp): one ETel broadcast receiver per process.
func CbsOpen(tsy string) int {
	p, n := cstr(tsy)
	return int(C.gs_cbs_open(p, n))
}
func CbsStart() int { return int(C.gs_cbs_start()) }

// CbsTake copies the completed page into buf and returns its length and data format.
func CbsTake(buf []byte) (n, format int) {
	var f C.int
	n = int(C.gs_cbs_take(ptr(buf), C.int(len(buf)), &f))
	return n, int(f)
}
func CbsCancel() { C.gs_cbs_cancel() }
func CbsClose()  { C.gs_cbs_close() }

// HWRM (runtime/hwrmglue.cpp).
func VibraStart(ms, intensity int) int { return int(C.gs_vibra_start(C.int(ms), C.int(intensity))) }
func VibraStop() int                   { return int(C.gs_vibra_stop()) }
func VibraEnabled() int                { return int(C.gs_vibra_enabled()) }
func Light(target, mode, duration, intensity, onMs, offMs int) int {
	return int(C.gs_light(C.int(target), C.int(mode), C.int(duration), C.int(intensity), C.int(onMs), C.int(offMs)))
}

// Sound (runtime/soundglue.cpp).
func SndSettings(volume, priority, pref int) int {
	return int(C.gs_snd_settings(C.int(volume), C.int(priority), C.int(pref)))
}
func SndTone(f1, f2, us, repeats, silenceUs int) int {
	return int(C.gs_snd_tone(C.int(f1), C.int(f2), C.int(us), C.int(repeats), C.int(silenceUs)))
}
func SndFile(path string, repeats, silenceUs int) int {
	p, n := cstr(path)
	return int(C.gs_snd_file(p, n, C.int(repeats), C.int(silenceUs)))
}

func SndData(b []byte, repeats, silenceUs int) int {
	return int(C.gs_snd_data(ptr(b), C.int(len(b)), C.int(repeats), C.int(silenceUs)))
}

// SndState returns 1 while a sound runs, else 0 and the sound's result.
func SndState() (state, result int) {
	var r C.int
	s := int(C.gs_snd_state(&r))
	return s, int(r)
}
func SndStop() { C.gs_snd_stop() }

// Thread exits (runtime/undglue.cpp): one undertaker per process.
func UndRecSize() int { return int(C.gs_und_rec_size()) }
func UndOpen() int    { return int(C.gs_und_open()) }
func UndStart() int   { return int(C.gs_und_start()) }

// UndTake writes the dead thread's record into buf (UndRecSize bytes) and returns its size or an error code.
func UndTake(buf []byte) int { return int(C.gs_und_take(ptr(buf), C.int(len(buf)))) }
func UndCancel()             { C.gs_und_cancel() }
func UndClose()              { C.gs_und_close() }

// Connection Monitor (runtime/connmonglue.cpp): one monitor per process.
func CmOpen() int  { return int(C.gs_cm_open()) }
func CmWatch() int { return int(C.gs_cm_watch()) }

// CmNext copies the oldest queued event (7 words) into ev and returns true, or false when none is queued.
func CmNext(ev *[7]uint32) bool { return C.gs_cm_next((*C.uint)(unsafe.Pointer(&ev[0]))) != 0 }
func CmDropped() uint32         { return uint32(C.gs_cm_dropped()) }
func CmCount() int              { return int(C.gs_cm_count()) }

// CmInfo returns the id and subconnection count of the connection at index (1-based).
func CmInfo(index uint32) (id, subs uint32, r int) {
	var i, s C.uint
	r = int(C.gs_cm_info(C.uint(index), &i, &s))
	return uint32(i), uint32(s), r
}
func CmGet(kind int, conn, sub, attr uint32) int {
	return int(C.gs_cm_get(C.int(kind), C.uint(conn), C.uint(sub), C.uint(attr)))
}

// CmTake returns the completed request's number and copies its string or package bytes into buf.
func CmTake(buf []byte) (v, n int) {
	var x C.int
	n = int(C.gs_cm_take(&x, ptr(buf), C.int(len(buf))))
	return int(x), n
}
func CmSetUint(conn, sub, attr, v uint32) int {
	return int(C.gs_cm_set_uint(C.uint(conn), C.uint(sub), C.uint(attr), C.uint(v)))
}
func CmCancel() { C.gs_cm_cancel() }
func CmClose()  { C.gs_cm_close() }

// Telephony (runtime/telglue.cpp): CTelephony, one slot per operation.
func TelOpen() int       { return int(C.gs_tel_open()) }
func TelStart(s int) int { return int(C.gs_tel_start(C.int(s))) }
func TelCancel(s int)    { C.gs_tel_cancel(C.int(s)) }

// TelTake copies slot s's completed result: numbers into w, strings ('\n' after each) into buf; returns their length.
func TelTake(s int, w *[8]int32, buf []byte) int {
	return int(C.gs_tel_take(C.int(s), (*C.int)(unsafe.Pointer(&w[0])), ptr(buf), C.int(len(buf))))
}

// Global notes and message queries (runtime/noteglue.cpp).
func GNoteShow(typ, tone int, text string) int {
	t, tn := cstr(text)
	return int(C.gs_gnote_show(C.int(typ), C.int(tone), t, tn))
}
func GNoteCancel(id int) int { return int(C.gs_gnote_cancel(C.int(id))) }
func GQueryStart(header, text string, softkeys, tone int) int {
	h, hn := cstr(header)
	t, tn := cstr(text)
	return int(C.gs_gquery_start(h, hn, t, tn, C.int(softkeys), C.int(tone)))
}
func GQueryReq(q int) int   { return int(C.gs_gquery_req(C.int(q))) }
func GQueryCancel(q int)    { C.gs_gquery_cancel(C.int(q)) }
func GQueryFree(q int)      { C.gs_gquery_free(C.int(q)) }
func GQueryKey(cmd int) int { return int(C.gs_gquery_key(C.int(cmd))) }

// UIBackground reports whether a UI build runs without its window (runtime/uiglue.cpp, "gosym:background").
func UIBackground() bool { return C.gs_ui_background() != 0 }

// The window server and the application architecture (runtime/wsglue.cpp).
func WsScreen() (w, h, r int) {
	var cw, ch C.int
	r = int(C.gs_ws_screen(&cw, &ch))
	return int(cw), int(ch), r
}
func WsShot(buf []byte) (w, h, r int) {
	var cw, ch C.int
	r = int(C.gs_ws_shot(ptr(buf), C.int(len(buf)), &cw, &ch))
	return int(cw), int(ch), r
}
func WsWake(idleS int) bool    { return C.gs_ws_wake(C.int(idleS)) != 0 }
func WsRaw(kind, a, b int) int { return int(C.gs_ws_raw(C.int(kind), C.int(a), C.int(b))) }
func WsChar(code int) int      { return int(C.gs_ws_char(C.int(code))) }
func WsFocus() int             { return int(C.gs_ws_focus()) }
func WsGroups(ids []int32) int {
	if len(ids) == 0 {
		return int(C.gs_ws_groups(nil, 0))
	}
	return int(C.gs_ws_groups((*C.int)(unsafe.Pointer(&ids[0])), C.int(len(ids))))
}
func WsGroupName(id int, buf []byte) int {
	return int(C.gs_ws_group_name(C.int(id), (*C.char)(ptr(buf)), C.int(len(buf))))
}
func AppList(buf []byte) int { return int(C.gs_app_list((*C.char)(ptr(buf)), C.int(len(buf)))) }
func AppStart(uid uint32, args string) int {
	a, an := cstr(args)
	return int(C.gs_app_start(C.uint(uid), a, an))
}
func AppTask(uid uint32, op int) int { return int(C.gs_app_task(C.uint(uid), C.int(op))) }

func ProcKill(pattern string, reason int) int {
	p, pn := cstr(pattern)
	return int(C.gs_proc_kill(p, pn, C.int(reason)))
}

func ProcSpawn(exe, args string) int {
	e, en := cstr(exe)
	a, an := cstr(args)
	return int(C.gs_proc_spawn(e, en, a, an))
}

func ProcRun(exe, args string) (exitType, reason, err int) {
	e, en := cstr(exe)
	a, an := cstr(args)
	var t, r C.int
	err = int(C.gs_proc_run(e, en, a, an, &t, &r))
	return int(t), int(r), err
}

// File server administration (runtime/fsglue.cpp). Each call runs on a worker thread and is awaited here, so the
// program's goroutines keep running: the file server may call back into this program meanwhile (a block device it
// serves, gosym/symbian/blockdev).
const (
	fsAdd = iota
	fsRemove
	fsMount
	fsExt
	fsMountExt
	fsFinalise
	fsDismount
	fsNotifyDismount
	fsName
	fsDrive
	fsVolume
	fsExtName
	fsOpenFiles
	fsRemount
)

type fsArgs struct {
	name, ext string
	drive     int
	a, b      int
	out       []byte
	sizes     *[2]C.longlong
	uid       *C.uint
	ints      *[3]C.int
}

func fsRun(op int, x fsArgs) int {
	n, nl := cstr(x.name)
	e, el := cstr(x.ext)
	var out *C.char
	if len(x.out) > 0 {
		out = (*C.char)(unsafe.Pointer(&x.out[0]))
	}
	var sizes *C.longlong
	if x.sizes != nil {
		sizes = &x.sizes[0]
	}
	var ints *C.int
	if x.ints != nil {
		ints = &x.ints[0]
	}
	id := int(C.gs_fs_start(C.int(op), n, nl, e, el, C.int(x.drive), C.int(x.a), C.int(x.b), out, C.int(len(x.out)),
		sizes, x.uid, ints))
	if id < 0 {
		return id
	}
	r, _ := Await(id, time.Time{})
	ReqRelease(id)
	return r
}

func FsAdd(name string) int    { return fsRun(fsAdd, fsArgs{name: name}) }
func FsRemove(name string) int { return fsRun(fsRemove, fsArgs{name: name}) }
func FsMount(name string, drive int, sync bool) int {
	return fsRun(fsMount, fsArgs{name: name, drive: drive, a: b2i(sync)})
}
func FsDismount(name string, drive int) int {
	return fsRun(fsDismount, fsArgs{name: name, drive: drive})
}
func FsExt(op int, name string, drive int) int {
	return fsRun(fsExt, fsArgs{name: name, drive: drive, a: op})
}
func FsMountExt(name, ext string, drive int, sync bool) int {
	return fsRun(fsMountExt, fsArgs{name: name, ext: ext, drive: drive, a: b2i(sync)})
}
func FsFinalise(drive, mode int) int { return fsRun(fsFinalise, fsArgs{drive: drive, a: mode}) }
func FsRemount(drive, flags int) int { return fsRun(fsRemount, fsArgs{drive: drive, a: flags}) }
func FsNotifyDismount(drive, mode, timeoutMs int) int {
	return fsRun(fsNotifyDismount, fsArgs{drive: drive, a: mode, b: timeoutMs})
}
func FsName(drive int) (string, int) {
	b := make([]byte, 256)
	r := fsRun(fsName, fsArgs{drive: drive, out: b})
	if r < 0 {
		return "", r
	}
	return string(b[:r]), 0
}
func FsDrive(drive int) (typ, driveAtt, mediaAtt, err int) {
	var o [3]C.int
	err = fsRun(fsDrive, fsArgs{drive: drive, ints: &o})
	return int(o[0]), int(o[1]), int(o[2]), err
}
func FsVolume(drive int) (name string, size, free int64, uid uint32, err int) {
	var sz [2]C.longlong
	var u C.uint
	b := make([]byte, 256)
	r := fsRun(fsVolume, fsArgs{drive: drive, out: b, sizes: &sz, uid: &u})
	if r < 0 {
		return "", 0, 0, 0, r
	}
	return string(b[:r]), int64(sz[0]), int64(sz[1]), uint32(u), 0
}

func FsExtName(drive, pos int) (string, int) {
	b := make([]byte, 256)
	r := fsRun(fsExtName, fsArgs{drive: drive, a: pos, out: b})
	if r < 0 {
		return "", r
	}
	return string(b[:r]), 0
}

func FsOpenFiles() (string, int) {
	b := make([]byte, 16384)
	r := fsRun(fsOpenFiles, fsArgs{out: b})
	if r < 0 {
		return "", r
	}
	return string(b[:r]), 0
}

// BackupStart starts a backup operation (bafl); op is 0 on error.
func BackupStart(flag int) (uintptr, int) {
	var e C.int
	p := C.gs_backup_start(C.int(flag), &e)
	return uintptr(p), int(e)
}

func BackupEnd(op uintptr, flag int, abort bool) int {
	return int(C.gs_backup_end(unsafe.Pointer(op), C.int(flag), C.int(b2i(abort))))
}

func BackupRunning() int { return int(C.gs_backup_running()) }

func b2i(v bool) int {
	if v {
		return 1
	}
	return 0
}

func ProcFind(pattern string) string {
	p, pn := cstr(pattern)
	b := make([]byte, 4096)
	n := C.gs_proc_find(p, pn, (*C.char)(unsafe.Pointer(&b[0])), C.int(len(b)))
	return string(b[:int(n)])
}
