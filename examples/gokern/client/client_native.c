//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only; the EXE gets symbian/client.cpp. */
__attribute__((weak)) int gkc_open(const char *name, int len) { (void)name; (void)len; return -5; }
__attribute__((weak)) int gkc_call(int fn, const void *in, int inlen, void *out, int outmax, int *outlen) { (void)fn; (void)in; (void)inlen; (void)out; (void)outmax; *outlen = 0; return -5; }
__attribute__((weak)) int gkc_hal(int group, int fn, const void *in, int inlen, void *out, int outmax, int *outlen) { (void)group; (void)fn; (void)in; (void)inlen; (void)out; (void)outmax; *outlen = 0; return -5; }
__attribute__((weak)) unsigned gkc_rom_header(void) { return 0; }
__attribute__((weak)) void gkc_peek(unsigned addr, void *dst, int n) { (void)addr; (void)dst; (void)n; }
