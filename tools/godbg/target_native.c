//go:build gosym_native

/* Weak stand-ins for TinyGo's own check link only; the EXE gets symbian/target.cpp. */
#define W __attribute__((weak))
W int gd_create(const char *path, int pathlen, const char *args, int argslen, int *process, int *thread) { (void)path; (void)pathlen; (void)args; (void)argslen; *process = 0; *thread = 0; return -5; }
W void gd_resume(void) {}
W void gd_kill(void) {}
W int gd_pid(void) { return 0; }
W int gd_exited(int *type, int *reason) { *type = 0; *reason = 0; return 1; }
W int gd_meminfo(unsigned int *code, unsigned int *codesize, unsigned int *data) { *code = 0; *codesize = 0; *data = 0; return -5; }
