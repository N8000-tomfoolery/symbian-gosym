//go:build gosym_native

/* Weak stand-in for TinyGo's own check link only; the EXE gets symbian/client.cpp. */
__attribute__((weak)) int glc_run(void *out, int max, int *len) { (void)out; (void)max; *len = 0; return -5; }
