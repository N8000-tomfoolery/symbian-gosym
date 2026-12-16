//go:build gosym_native && !gosym_kernel

/* Weak stand-ins for TinyGo's own check link only; the EXE gets gosym/runtime/kdriverglue.cpp. */
#define W __attribute__((weak))
W int gs_kd_open(const char *name, int len) { (void)name; (void)len; return -5; }
W void gs_kd_close(int h) { (void)h; }
W int gs_kd_call(int h, int fn, const void *in, int inlen, void *out, int outmax, int *outlen) { (void)h; (void)fn; (void)in; (void)inlen; (void)out; (void)outmax; *outlen = 0; return -5; }
W int gs_kd_hal(int group, int fn, const void *in, int inlen, void *out, int outmax, int *outlen) { (void)group; (void)fn; (void)in; (void)inlen; (void)out; (void)outmax; *outlen = 0; return -5; }
W unsigned int gs_kd_rom_root(void) { return 0; }
W unsigned int gs_kd_rom_header(void) { return 0; }
W void gs_kd_peek(unsigned int addr, void *dst, int n) { (void)addr; (void)dst; (void)n; }
