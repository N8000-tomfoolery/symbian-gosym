# gosym: gdb support for TinyGo programs built by gosym (native backend), loaded by `gosym debug`.
#
#   info goroutines            every live goroutine: state, where it is (first frame outside the runtime), its entry
#   goroutine N bt             the backtrace of goroutine N (N from info goroutines)
#   Go values print readably: strings as "text", slices as len/cap/[elements], interfaces with their dynamic type,
#   maps with their size (TinyGo's DWARF has no key/value types for maps).
#
# The goroutine list is internal/task.allTasks, which gosym adds to TinyGo (runtime/tinygo-patches.sh).
# A parked goroutine stopped inside tinygo_swapTask: `push {r4-r11, lr}`, then its sp went into task.state.sp.
# `frame view` makes a frame there (pc just after the push), and the unwinder below gives gdb that frame's caller:
# r4-r11 and lr from the stack, sp after them. gdb then unwinds the goroutine with the right registers. Nothing
# is written to the phone's registers (writing r11, the frame pointer, made gdb hang).
#
# The program's memory is readable only while the phone is stopped inside the program (a breakpoint in it, or a
# stop where its process is current): Symbian's multiple memory model maps each process's data separately.

import os
import re
import time

import gdb
import gdb.unwinder

RUNTIME_PREFIXES = ("runtime.", "internal/task.", "internal/futex.", "tinygo_", "sync.", "time.Sleep",
                    "gosym/symbian/internal/sys.Await")
SAVED = ["r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"]
MAX_FRAMES = 32
_TRACE = os.environ.get("GOSYM_GDB_TRACE")      # a file: log each step (python _TRACE = '/path' in gdb)


def _trace(msg):
    if _TRACE:
        with open(_TRACE, "a") as fh:
            fh.write("%.3f %s\n" % (time.time(), msg))


def _eval(expr):
    return gdb.parse_and_eval(expr)


def _u32(addr):
    return int.from_bytes(bytes(gdb.selected_inferior().read_memory(addr, 4)), "little")


def _swap_pc():
    """Where a parked goroutine stands: tinygo_swapTask + 4 (after its push)."""
    return (int(_eval("(unsigned)&tinygo_swapTask")) & ~1) + 4


class _GoroutineUnwinder(gdb.unwinder.Unwinder):
    """Unwinds the frame that `frame view SP SWAP_PC` makes for a parked goroutine."""

    def __init__(self):
        super().__init__("gosym-goroutines")
        self.swap_pc = None
        self.sp = None

    def __call__(self, pending):
        if self.swap_pc is None or self.sp is None:
            return None
        # A `frame view` frame answers register reads from the stopped CPU, not with its own pc/sp: use pc() and
        # the goroutine's sp that _frames_of set.
        pc = int(pending.pc()) if hasattr(pending, "pc") else int(pending.read_register("pc"))
        _trace("unwinder: pc 0x%x (want 0x%x)" % (pc, self.swap_pc))
        if pc != self.swap_pc:
            return None
        sp = self.sp
        u32 = gdb.lookup_type("unsigned int")
        ui = pending.create_unwind_info(gdb.unwinder.FrameId(sp, pc))
        for i, r in enumerate(SAVED):
            ui.add_saved_register(r, gdb.Value(_u32(sp + 4 * i)).cast(u32))
        lr = _u32(sp + 32)
        ui.add_saved_register("pc", gdb.Value(lr & ~1).cast(u32))
        ui.add_saved_register("lr", gdb.Value(lr).cast(u32))
        ui.add_saved_register("sp", gdb.Value(sp + 36).cast(u32))
        return ui


_UNWINDER = _GoroutineUnwinder()
gdb.unwinder.register_unwinder(None, _UNWINDER, replace=True)


def _tasks():
    t = _eval("'internal/task.allTasks'")
    seen = 0
    while int(t) != 0 and seen < 10000:
        yield t
        t = t["AllNext"]
        seen += 1


def _queue_members(head):
    out = set()
    t, n = head, 0
    while int(t) != 0 and n < 10000:
        out.add(int(t))
        t = t["Next"]
        n += 1
    return out


def _part_ptr(name, part, typ):
    """A part of a global that LLVM split into pieces (name.0, name.1, ...). gdb places such composite globals
    with the code offset instead of the data offset, so read the part through its own (correctly placed) symbol."""
    addr = int(_eval("(unsigned)&'%s.%d'" % (name, part)))
    return _eval("*(%s *)0x%x" % (typ, addr))


def _states():
    cur = int(_eval("'internal/task.currentTask'"))
    try:
        runq = _queue_members(_part_ptr("runtime.runqueue", 0, "'internal/task.Task' *"))
    except gdb.error:
        try:
            runq = _queue_members(_eval("'runtime.runqueue'")["head"])
        except gdb.error:
            runq = set()
    try:
        sleepq = _queue_members(_eval("'runtime.sleepQueue'"))
    except gdb.error:
        sleepq = set()
    return cur, runq, sleepq


def _state_name(t, cur, runq, sleepq):
    a = int(t)
    if a == cur:
        return "running"
    if a in runq:
        return "runnable"
    if a in sleepq:
        return "sleeping"
    return "waiting"


def _walk(f, skip_first=False):
    """(name, location) of f and its callers. Stops at tinygo_startTask (the bottom of every goroutine; gdb can
    hang unwinding past it), at code without debug info, when a frame repeats, and after MAX_FRAMES."""
    out = []
    prev = None
    n = 0
    while f is not None and n < MAX_FRAMES:
        name = f.name()
        _trace("frame %d pc 0x%x %s" % (n, f.pc(), name))
        try:                                       # inlined frames share pc and sp: the name tells them apart
            key = (f.pc(), int(f.read_register("sp")), name)
        except (gdb.error, ValueError):
            key = (f.pc(), None, name)
        if key == prev:
            break
        prev = key
        where = _where(f)
        if out and out[-1] == (name, where) and len(out) > 1 and out[-2] == (name, where):
            # The same function and line three times: a function that never returns (an endless loop) need not
            # save its return address, and gdb then unwinds into garbage.
            out.append(("...", "(the frames below this one are unknown)"))
            break
        if not (skip_first and n == 0):
            out.append((name or "0x%x" % f.pc(), where))
        n += 1
        if name == "tinygo_startTask" or (name is None and n > 1):
            break
        try:
            f = f.older()
        except gdb.error as e:
            _trace("older() failed: %s" % e)
            break
    return out


def _frames_of(t, cur):
    """(name, location) of the frames of goroutine t, innermost first."""
    if int(t) == cur:
        return _walk(gdb.newest_frame())
    sp = int(t["state"]["sp"])
    _UNWINDER.swap_pc = _swap_pc()
    _UNWINDER.sp = sp
    _trace("goroutine 0x%x sp 0x%x" % (int(t), sp))
    try:
        gdb.execute("select-frame view 0x%x 0x%x" % (sp, _UNWINDER.swap_pc), to_string=True)
        return _walk(gdb.selected_frame(), skip_first=True)
    finally:
        _UNWINDER.sp = None
        try:
            gdb.newest_frame().select()
        except gdb.error:
            pass


def _where(f):
    sal = f.find_sal()
    if sal.symtab is not None:
        return "%s:%d" % (sal.symtab.filename.split("/")[-1], sal.line)
    return "0x%x" % f.pc()


def _plain(name):
    """"(*internal/task.state).pause" -> "internal/task.state).pause", so the package prefix test works."""
    return name.lstrip("(*")


def _summary(frames):
    """The first frame outside the runtime, and what started the goroutine (its function, or "main goroutine")."""
    user = next((f for f in frames if not _plain(f[0]).startswith(RUNTIME_PREFIXES)), frames[0] if frames else None)
    names = [f[0] for f in frames]
    if "main.main" in names:
        return user, ("main goroutine", "")
    entry = None
    for f in frames:
        if not f[0].startswith(("0x", "tinygo_startTask", "<goroutine wrapper>", "...")):
            entry = f
    return user, entry


def _check_memory():
    try:
        int(_eval("'internal/task.allTasks'"))
        return True
    except gdb.MemoryError:
        gdb.write("gosym: the program's memory is not readable here: stop inside the program first "
                  "(a breakpoint in it; Symbian maps each process's data separately).\n")
    except gdb.error as e:
        gdb.write("gosym: no goroutine list (%s). Build with gosym debug (gosym's TinyGo root).\n" % e)
    return False


class InfoGoroutines(gdb.Command):
    """List the goroutines of the TinyGo program: info goroutines"""

    def __init__(self):
        super().__init__("info goroutines", gdb.COMMAND_STACK)

    def invoke(self, arg, from_tty):
        if not _check_memory():
            return
        cur, runq, sleepq = _states()
        for i, t in enumerate(_tasks(), 1):
            state = _state_name(t, cur, runq, sleepq)
            try:
                frames = _frames_of(t, cur)
                user, entry = _summary(frames)
                where = "%s %s" % user if user else "?"
                started = " (%s)" % entry[0] if entry and entry[0] == "main goroutine" else \
                    " (started as %s)" % entry[0] if entry and entry != user else ""
            except gdb.error as e:
                where, started = "<%s>" % e, ""
            mark = "*" if state == "running" else " "
            gdb.write("%s %3d  %-9s %s%s\n" % (mark, i, state, where, started))


class Goroutine(gdb.Command):
    """Commands for one goroutine: goroutine N bt"""

    def __init__(self):
        super().__init__("goroutine", gdb.COMMAND_STACK)

    def invoke(self, arg, from_tty):
        parts = arg.split()
        if len(parts) != 2 or parts[1] not in ("bt", "backtrace"):
            gdb.write("usage: goroutine N bt\n")
            return
        if not _check_memory():
            return
        n = int(parts[0])
        cur, runq, sleepq = _states()
        for i, t in enumerate(_tasks(), 1):
            if i == n:
                gdb.write("goroutine %d (%s):\n" % (n, _state_name(t, cur, runq, sleepq)))
                for k, (name, where) in enumerate(_frames_of(t, cur)):
                    gdb.write("#%-2d %s at %s\n" % (k, name, where))
                return
        gdb.write("no goroutine %d\n" % n)


# ---- pretty printers ----

def _read(addr, n):
    return bytes(gdb.selected_inferior().read_memory(addr, n))


class StringPrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        n = int(self.v["len"])
        p = int(self.v["ptr"])
        if n == 0:
            return '""'
        try:
            b = _read(p, min(n, 512))
        except gdb.MemoryError:
            return "<string len %d at 0x%x, not readable>" % (n, p)
        s = b.decode("utf-8", "replace")
        return '"%s"%s' % (s.replace("\\", "\\\\").replace('"', '\\"'), "..." if n > 512 else "")


class SlicePrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        return "%s len %d cap %d" % (self.v.type.strip_typedefs().tag or "slice", int(self.v["len"]), int(self.v["cap"]))

    def children(self):
        n = min(int(self.v["len"]), 64)
        p = self.v["ptr"]
        for i in range(n):
            yield "[%d]" % i, (p + i).dereference()

    def display_hint(self):
        return "array"


def _go_type(sym):
    """TinyGo's type descriptor symbol -> Go notation: reflect/types.type:pointer:named:errors.errorString
    -> *errors.errorString."""
    for pre in ("reflect/types.type:", "type:"):
        if sym.startswith(pre):
            sym = sym[len(pre):]
    out = ""
    while True:
        for pre, go in (("pointer:", "*"), ("slice:", "[]"), ("named:", ""), ("basic:", ""), ("chan:", "chan ")):
            if sym.startswith(pre):
                out += go
                sym = sym[len(pre):]
                break
        else:
            # gdb prints some Go symbols as pkg[Name]: back to pkg.Name
            return out + re.sub(r"(\w)\[([^\[\]]+)\]", r"\1.\2", sym)


class InterfacePrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        tc = int(self.v["typecode"])
        if tc == 0:
            return "nil"
        name = gdb.execute("info symbol 0x%x" % tc, to_string=True).strip()
        if name.startswith("No symbol"):
            return "(type at 0x%x) 0x%x" % (tc, int(self.v["value"]))
        return "(%s) 0x%x" % (_go_type(name.split(" in section")[0].split(" + ")[0]), int(self.v["value"]))


class MapPrinter:
    def __init__(self, v):
        self.v = v

    def to_string(self):
        if int(self.v) == 0:
            return "map nil"
        m = self.v.dereference()
        return "map %d entries (key %d bytes, value %d bytes)" % (int(m["count"]), int(m["keySize"]), int(m["valueSize"]))


def _fields(t):
    try:
        return [f.name for f in t.fields()]
    except TypeError:
        return []


def lookup(v):
    t = v.type.strip_typedefs()
    if t.code == gdb.TYPE_CODE_PTR:
        tt = t.target().strip_typedefs()
        if tt.code == gdb.TYPE_CODE_STRUCT and _fields(tt)[:6] == ["buckets", "seed", "count", "keySize", "valueSize", "bucketBits"]:
            return MapPrinter(v)
        return None
    if t.code != gdb.TYPE_CODE_STRUCT:
        return None
    f = _fields(t)
    tag = t.tag or ""
    if tag == "string" and f == ["ptr", "len"]:
        return StringPrinter(v)
    if tag.startswith("[]") and f == ["ptr", "len", "cap"]:
        return SlicePrinter(v)
    if f == ["typecode", "value"]:
        return InterfacePrinter(v)
    return None


class GoGlobal(gdb.Command):
    """Print a Go global that LLVM split into pieces (name.0, name.1, ...): go-global 'pkg.name'
    gdb places split globals at a wrong address; this rebuilds the value from its parts (which have correctly
    placed symbols), so the Go printers apply."""

    def __init__(self):
        super().__init__("go-global", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        name = arg.strip().strip("'")
        try:
            v = _eval("'%s'" % name)
            t = v.type.strip_typedefs()
        except gdb.error as e:
            gdb.write("%s\n" % e)
            return
        try:
            int(_eval("(unsigned)&'%s.0'" % name))
        except gdb.error:
            gdb.write("%s = %s\n" % (name, v))         # not split: the normal value is right
            return
        buf = bytearray(t.sizeof)
        for i, f in enumerate(t.fields()):
            a = int(_eval("(unsigned)&'%s.%d'" % (name, i)))
            n = f.type.sizeof
            off = f.bitpos // 8
            buf[off:off + n] = bytes(gdb.selected_inferior().read_memory(a, n))
        gdb.write("%s = %s\n" % (name, gdb.Value(bytes(buf), t)))


InfoGoroutines()
Goroutine()
GoGlobal()
gdb.pretty_printers.append(lookup)
gdb.write("gosym: Go support loaded (info goroutines, goroutine N bt, Go value printers)\n")
