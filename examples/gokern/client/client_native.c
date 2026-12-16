//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only; the EXE gets symbian/client.cpp. */
__attribute__((weak)) int gkc_open(const char *name, int len) { (void)name; (void)len; return -5; }
__attribute__((weak)) int gkc_call(int fn, const void *in, int inlen, void *out, int outmax, int *outlen) { (void)fn; (void)in; (void)inlen; (void)out; (void)outmax; *outlen = 0; return -5; }
