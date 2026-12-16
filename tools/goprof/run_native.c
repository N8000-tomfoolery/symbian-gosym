//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only; the EXE gets symbian/run.cpp. */
__attribute__((weak)) int gp_start(const char *exe, const char *args) { (void)exe; (void)args; return -5; }
__attribute__((weak)) int gp_running(void) { return 0; }
