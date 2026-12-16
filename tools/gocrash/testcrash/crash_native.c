//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only; the EXE gets symbian/crash.cpp. */
__attribute__((weak)) void tc_crash(int v) { (void)v; }
__attribute__((weak)) void tc_crash_rom(int v) { (void)v; }
