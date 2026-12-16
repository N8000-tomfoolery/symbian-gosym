/* gosym: the platform functions under wasi.c. e32glue.cpp implements them on the phone; wasi.c itself
 * implements them on the PC (reference runs). */
#ifndef GOSYM_HOST_H
#define GOSYM_HOST_H
#ifdef __cplusplus
extern "C" {
#endif

void gs_out(int fd, const unsigned char *p, unsigned n);   /* stdout (1) / stderr (2) bytes */
void gs_log(const unsigned char *p, unsigned n);           /* symbian.Log: debug log only */
unsigned long long gs_realtime_ns(void);                   /* ns since 1970-01-01 UTC */
unsigned long long gs_monotonic_ns(void);
void gs_sleep_ns(unsigned long long ns);
void gs_random(unsigned char *p, unsigned n);              /* entropy for crypto/rand */
unsigned gs_ticks_ms(void);                                /* symbian.Ticks */
int gs_argc(void);
const char *gs_argv(int i);
void gs_data_range(unsigned long *start, unsigned long *end); /* this EXE's .data + .bss (native GC roots) */
void *gs_heap_reserve(unsigned max);                     /* native: the Go heap region, nothing committed */
int gs_heap_commit(unsigned size);                         /* native: its first size bytes committed and zero */

int gosym_run(void);   /* in wasi.c or native.c: runs the Go program, returns its exit code */

#ifdef __cplusplus
}
#endif
#endif
