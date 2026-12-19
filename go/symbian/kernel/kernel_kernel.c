//go:build gosym_kernel

/* Weak stand-ins for TinyGo's check link only. The driver gets the real functions from runtime/kernel/kglue.cpp. */
__attribute__((weak)) void gk_log(const void *p, unsigned int n) { (void)p; (void)n; }
__attribute__((weak)) unsigned int gk_ticks(void) { return 0; }
__attribute__((weak)) int gk_tick_us(void) { return 1000; }
__attribute__((weak)) int gk_free_ram(void) { return 0; }
__attribute__((weak)) unsigned int gk_wakeups(void) { return 0; }
__attribute__((weak)) unsigned int gk_next(unsigned int sources, int *fn, int *inlen, int *outmax, int *source, unsigned int *caps) { (void)sources; (void)fn; (void)inlen; (void)outmax; (void)source; (void)caps; return 0; }
__attribute__((weak)) int gk_hal(int group) { (void)group; return -5; }
__attribute__((weak)) int gk_require(int source, int fn, unsigned int mask) { (void)source; (void)fn; (void)mask; return -5; }
__attribute__((weak)) int gk_safe_read(unsigned int addr, void *dst, int n) { (void)addr; (void)dst; (void)n; return -6; }
__attribute__((weak)) int gk_rom_patch(unsigned int addr, const void *src, int n) { (void)addr; (void)src; (void)n; return -5; }
__attribute__((weak)) int gk_rom_restore(unsigned int addr) { (void)addr; return -5; }
__attribute__((weak)) int gk_kernel_write(unsigned int addr, const void *old, const void *nw, int n) { (void)addr; (void)old; (void)nw; (void)n; return -5; }
__attribute__((weak)) void gk_rom_range(unsigned int *base, unsigned int *size) { *base = 0; *size = 0; }
__attribute__((weak)) unsigned int gk_superpage(void) { return 0; }
__attribute__((weak)) void gk_read_in(unsigned int req, void *dst, int n) { (void)req; (void)dst; (void)n; }
__attribute__((weak)) void gk_complete(unsigned int req, const void *out, int n, int result) { (void)req; (void)out; (void)n; (void)result; }
__attribute__((weak)) int gk_watch(unsigned int mask) { (void)mask; return -5; }
__attribute__((weak)) int gk_next_event(int *kind, unsigned int *ticks, void *name, int max, int *len, unsigned int *lost) { (void)kind; (void)ticks; (void)name; (void)max; (void)len; (void)lost; return 0; }
__attribute__((weak)) int gs_idle_wait(long long us) { (void)us; return 0; }
__attribute__((weak)) int gs_events_pending(void) { return 0; }
#define W __attribute__((weak))
W int gk_handle_args(int source, int fn, const unsigned char *types, int n) { (void)source; (void)fn; (void)types; (void)n; return -5; }
W void gk_release(unsigned int obj) { (void)obj; }
W int gk_dbg_attach(unsigned int thread, unsigned int process) { (void)thread; (void)process; return -5; }
W void gk_dbg_detach(void) {}
W unsigned int gk_dbg_next_stop(unsigned int *regs, int *exc, unsigned int *fault) { (void)regs; (void)exc; (void)fault; return 0; }
W int gk_dbg_set_regs(unsigned int token, const unsigned int *regs) { (void)token; (void)regs; return -5; }
W int gk_dbg_resume(unsigned int token, int pass) { (void)token; (void)pass; return -5; }
W int gk_dbg_read(unsigned int addr, void *dst, int n) { (void)addr; (void)dst; (void)n; return -5; }
W int gk_dbg_write(unsigned int addr, const void *src, int n) { (void)addr; (void)src; (void)n; return -5; }
W int gk_dbg_break(unsigned int addr, int size, unsigned int value) { (void)addr; (void)size; (void)value; return -5; }
W int gk_dbg_unbreak(unsigned int addr) { (void)addr; return -5; }
W int gk_crash_watch(int on) { (void)on; return -5; }
W int gk_crash_next(void *out, int max, unsigned int *lost) { (void)out; (void)max; *lost = 0; return 0; }
W int gk_trace_start(unsigned int mask, int words) { (void)mask; (void)words; return -5; }
W int gk_trace_read(unsigned int *dst, int max) { (void)dst; (void)max; return 0; }
W void gk_trace_stop(void) {}
W void gk_trace_status(unsigned int *records, unsigned int *dropped, unsigned int *queued, unsigned int *hz) { *records = 0; *dropped = 0; *queued = 0; *hz = 0; }
W int gk_prof_start(int period, int samples) { (void)period; (void)samples; return -5; }
W int gk_prof_read(unsigned int *dst, int max) { (void)dst; (void)max; return 0; }
W void gk_prof_stop(void) {}
W void gk_prof_status(unsigned int *taken, unsigned int *dropped, unsigned int *tick) { *taken = 0; *dropped = 0; *tick = 0; }
W void gk_lmsg_info(unsigned int req, unsigned int *channel, int *device, unsigned int *args) { (void)req; *channel = 0; *device = 0; args[0] = args[1] = args[2] = 0; }
W unsigned int gk_lreq_take(unsigned int req) { (void)req; return 0; }
W int gk_lreq_complete(unsigned int h, int reason) { (void)h; (void)reason; return -1; }
W int gk_client_mem(int kind, unsigned int h, int op, unsigned int addr, void *buf, int len, int offset, int mode) { (void)kind; (void)h; (void)op; (void)addr; (void)buf; (void)len; (void)offset; (void)mode; return -5; }
W int gk_client_name(int kind, unsigned int h, void *buf, int max) { (void)kind; (void)h; (void)buf; (void)max; return -1; }
W int gk_obj_open(int type, const void *name, int len, unsigned int *obj) { (void)type; (void)name; (void)len; *obj = 0; return -5; }
W int gk_obj_name(unsigned int obj, void *buf, int max) { (void)obj; (void)buf; (void)max; return 0; }
W int gk_obj_set_name(unsigned int obj, const void *name, int len) { (void)obj; (void)name; (void)len; return -5; }
W int gk_prop_delete(unsigned int category, unsigned int key) { (void)category; (void)key; return -5; }
