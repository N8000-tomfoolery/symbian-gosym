//go:build !gosym_native

package sys

// Outside a gosym native build there are no Symbian services: every call fails with KErrNotSupported (-5), so
// programs still build and run their tests on the PC.

const Supported = false

const notSupported = -5

func ReqPoll(id int) int                                           { return notSupported }
func ReqOutLen(id, i int) int                                      { return notSupported }
func ReqRelease(id int)                                            {}
func ReqCancel(id int)                                             {}
func OwnSID() uint32                                               { return 0 }
func PropDefine(cat, key uint32, typ, read int) int                { return notSupported }
func PropDelete(cat, key uint32) int                               { return notSupported }
func PropSetInt(cat, key uint32, v int) int                        { return notSupported }
func PropGetInt(cat, key uint32) (int, int)                        { return 0, notSupported }
func PropSetBytes(cat, key uint32, b []byte) int                   { return notSupported }
func PropGetBytes(cat, key uint32, buf []byte) int                 { return notSupported }
func PropAttach(cat, key uint32) int                               { return notSupported }
func PropSubscribe(h int) int                                      { return notSupported }
func PropClose(h int)                                              {}
func SrvStart(name string) int                                     { return notSupported }
func SrvStartSharing(name string, sharing int) int                 { return notSupported }
func SrvNext(id int) (r, session, fn, slot int)                    { return notSupported, 0, 0, 0 }
func MsgInt(s, i int) int                                          { return 0 }
func MsgDesLen(s, i int) int                                       { return notSupported }
func MsgDesMax(s, i int) int                                       { return notSupported }
func MsgRead(s, i int, buf []byte, off int) int                    { return notSupported }
func MsgWrite(s, i int, b []byte, off int) int                     { return notSupported }
func MsgWriteInt(s, i, v int) int                                  { return notSupported }
func MsgClientSID(s int) uint32                                    { return 0 }
func MsgHasCap(s, c int) bool                                      { return false }
func MsgComplete(s, code int)                                      {}
func MsgDrop(s int)                                                {}
func SesConnect(name string, major, minor, build, slots int) int   { return notSupported }
func SesClose(h int)                                               {}
func SesCall(h, fn int, args *[4]Arg) int                          { return notSupported }
func ProcStart(exe, args string) int                               { return notSupported }
func ProcRendezvous(err int)                                       {}
func Wakeups() uint32                                              { return 0 }
func ProcRecSize() int                                             { return 0 }
func ProcList(buf []byte, max int) int                             { return notSupported }
func OwnPID() uint32                                               { return 0 }
func UICall(op, a int, b, out []byte) int                          { return notSupported }
func UIPoll(id int) int                                            { return notSupported }
func UIRelease(id int)                                             {}
func UINext() (r, kind, id, index int)                             { return notSupported, 0, 0, 0 }
func CbsOpen(tsy string) int                                       { return notSupported }
func CbsStart() int                                                { return notSupported }
func CbsTake(buf []byte) (n, format int)                           { return 0, 0 }
func CbsCancel()                                                   {}
func CbsClose()                                                    {}
func VibraStart(ms, intensity int) int                             { return notSupported }
func VibraStop() int                                               { return notSupported }
func VibraEnabled() int                                            { return notSupported }
func Light(target, mode, duration, intensity, onMs, offMs int) int { return notSupported }
func SndSettings(volume, priority, pref int) int                   { return notSupported }
func SndTone(f1, f2, us, repeats, silenceUs int) int               { return notSupported }
func SndFile(path string, repeats, silenceUs int) int              { return notSupported }
func SndState() (state, result int)                                { return 0, notSupported }
func SndStop()                                                     {}
func SndData(b []byte, repeats, silenceUs int) int                 { return notSupported }

func UndRecSize() int                              { return 0 }
func UndOpen() int                                 { return notSupported }
func UndStart() int                                { return notSupported }
func UndTake(buf []byte) int                       { return notSupported }
func UndCancel()                                   {}
func UndClose()                                    {}
func CmOpen() int                                  { return notSupported }
func CmWatch() int                                 { return notSupported }
func CmNext(ev *[7]uint32) bool                    { return false }
func CmDropped() uint32                            { return 0 }
func CmCount() int                                 { return notSupported }
func CmInfo(index uint32) (id, subs uint32, r int) { return 0, 0, notSupported }
func CmGet(kind int, conn, sub, attr uint32) int   { return notSupported }
func CmTake(buf []byte) (v, n int)                 { return 0, 0 }
func CmCancel()                                    {}
func CmClose()                                     {}
func CmSetUint(conn, sub, attr, v uint32) int      { return notSupported }
func TelOpen() int                                 { return notSupported }
func TelStart(s int) int                           { return notSupported }
func TelCancel(s int)                              {}
func TelTake(s int, w *[8]int32, buf []byte) int   { return 0 }

func GNoteShow(typ, tone int, text string) int                { return notSupported }
func GNoteCancel(id int) int                                  { return notSupported }
func GQueryStart(header, text string, softkeys, tone int) int { return notSupported }
func GQueryReq(q int) int                                     { return notSupported }
func GQueryCancel(q int)                                      {}
func GQueryFree(q int)                                        {}
func GQueryKey(cmd int) int                                   { return 0 }
func UIBackground() bool                                      { return false }

func WsWake(idleS int) bool                                  { return false }
func WsScreen() (w, h, r int)                                { return 0, 0, notSupported }
func WsShot(buf []byte) (w, h, r int)                        { return 0, 0, notSupported }
func WsRaw(kind, a, b int) int                               { return notSupported }
func WsChar(code int) int                                    { return notSupported }
func WsFocus() int                                           { return notSupported }
func WsGroups(ids []int32) int                               { return notSupported }
func WsGroupName(id int, buf []byte) int                     { return notSupported }
func AppList(buf []byte) int                                 { return notSupported }
func AppStart(uid uint32, args string) int                   { return notSupported }
func AppTask(uid uint32, op int) int                         { return notSupported }
func ProcKill(pattern string, reason int) int                { return notSupported }
func ProcSpawn(exe, args string) int                         { return notSupported }
func ProcRun(exe, args string) (int, int, int)               { return 0, 0, notSupported }
func FsAdd(name string) int                                  { return notSupported }
func FsRemove(name string) int                               { return notSupported }
func FsMount(name string, drive int, sync bool) int          { return notSupported }
func FsDismount(name string, drive int) int                  { return notSupported }
func FsExt(op int, name string, drive int) int               { return notSupported }
func FsMountExt(name, ext string, drive int, sync bool) int  { return notSupported }
func FsFinalise(drive, mode int) int                         { return notSupported }
func FsRemount(drive, flags int) int                         { return notSupported }
func FsExtName(drive, pos int) (string, int)                 { return "", notSupported }
func FsOpenFiles() (string, int)                             { return "", notSupported }
func BackupStart(flag int) (uintptr, int)                    { return 0, notSupported }
func BackupEnd(op uintptr, flag int, abort bool) int         { return notSupported }
func BackupRunning() int                                     { return notSupported }
func FsNotifyDismount(drive, mode, timeoutMs int) int        { return notSupported }
func FsName(drive int) (string, int)                         { return "", notSupported }
func FsDrive(drive int) (int, int, int, int)                 { return 0, 0, 0, notSupported }
func FsVolume(drive int) (string, int64, int64, uint32, int) { return "", 0, 0, 0, notSupported }
func ProcFind(pattern string) string                         { return "" }
