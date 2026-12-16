//go:build gosym_kernel

/* Weak stand-ins for TinyGo's check link only. The driver gets the real functions from runtime/kernel/kglue.cpp. */
__attribute__((weak)) void gk_log(const void *p, unsigned int n) { (void)p; (void)n; }
__attribute__((weak)) unsigned int gk_ticks(void) { return 0; }
__attribute__((weak)) int gk_tick_us(void) { return 1000; }
__attribute__((weak)) int gk_free_ram(void) { return 0; }
__attribute__((weak)) unsigned int gk_wakeups(void) { return 0; }
__attribute__((weak)) unsigned int gk_next(int *fn, int *inlen, int *outmax) { (void)fn; (void)inlen; (void)outmax; return 0; }
__attribute__((weak)) void gk_read_in(unsigned int req, void *dst, int n) { (void)req; (void)dst; (void)n; }
__attribute__((weak)) void gk_complete(unsigned int req, const void *out, int n, int result) { (void)req; (void)out; (void)n; (void)result; }
__attribute__((weak)) int gk_watch(unsigned int mask) { (void)mask; return -5; }
__attribute__((weak)) int gk_next_event(int *kind, unsigned int *ticks, void *name, int max, int *len, unsigned int *lost) { (void)kind; (void)ticks; (void)name; (void)max; (void)len; (void)lost; return 0; }
__attribute__((weak)) int gs_idle_wait(long long us) { (void)us; return 0; }
__attribute__((weak)) int gs_events_pending(void) { return 0; }
