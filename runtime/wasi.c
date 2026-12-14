/* gosym: WASI preview 1 and the "symbian" import module for a wasm2c-translated Go program.
 *
 * One file for both targets:
 *   - the phone: Open C + e32glue.cpp give the gs_* platform functions (gosym-host.h);
 *   - the PC: this file gives them itself and has main() (gosym host: a reference run of the same C).
 *
 * Every WASI preview 1 function exists, so any Go program links. Working: arguments, stdout/stderr, clocks,
 * sleeping (poll_oneoff with clock subscriptions), random, exit. No files and no sockets yet: those return
 * ENOSYS ("function not implemented" in Go) or EBADF. The program's wasm2c module name is always "app". */
#ifndef __SYMBIAN32__
#define _POSIX_C_SOURCE 200809L
#endif
#include <stdint.h>
#include <string.h>
#include <setjmp.h>
#include "wasm-rt.h"
#include "wasm-rt-impl.h"
#include "app.h"
#include "gosym-config.h"
#include "gosym-host.h"

struct w2c_wasi__snapshot__preview1 { wasm_rt_memory_t *mem; };
struct w2c_symbian { wasm_rt_memory_t *mem; };
typedef struct w2c_wasi__snapshot__preview1 wasi_t;
typedef struct w2c_symbian sym_t;

/* WASI errno values */
enum { E_OK = 0, E_BADF = 8, E_FAULT = 21, E_INVAL = 28, E_NOSYS = 52, E_SPIPE = 70 };

#define MEM(w) ((w)->mem->data)
#define CHECK(w, a, n) do { if ((u64)(a) + (u64)(n) > (w)->mem->size) return E_FAULT; } while (0)
static void st16(u8 *m, u32 a, u16 v) { memcpy(m + a, &v, 2); }
static void st32(u8 *m, u32 a, u32 v) { memcpy(m + a, &v, 4); }
static void st64(u8 *m, u32 a, u64 v) { memcpy(m + a, &v, 8); }
static u16 ld16(const u8 *m, u32 a) { u16 v; memcpy(&v, m + a, 2); return v; }
static u32 ld32(const u8 *m, u32 a) { u32 v; memcpy(&v, m + a, 4); return v; }
static u64 ld64(const u8 *m, u32 a) { u64 v; memcpy(&v, m + a, 8); return v; }
static void say(int fd, const char *s) { gs_out(fd, (const unsigned char *)s, (unsigned)strlen(s)); }
#define STDIO(fd) ((fd) <= 2)
#define W(name) w2c_wasi__snapshot__preview1_##name

/* ---- arguments and environment ---- */
u32 W(args_sizes_get)(wasi_t *w, u32 argc, u32 size) {
  int i; u32 total = 0;
  CHECK(w, argc, 4); CHECK(w, size, 4);
  for (i = 0; i < gs_argc(); i++) total += (u32)strlen(gs_argv(i)) + 1;
  st32(MEM(w), argc, (u32)gs_argc()); st32(MEM(w), size, total); return E_OK;
}
u32 W(args_get)(wasi_t *w, u32 argv, u32 buf) {
  int i; u32 off = 0;
  for (i = 0; i < gs_argc(); i++) {
    u32 n = (u32)strlen(gs_argv(i)) + 1;
    CHECK(w, argv + 4 * (u32)i, 4); CHECK(w, buf + off, n);
    st32(MEM(w), argv + 4 * (u32)i, buf + off); memcpy(MEM(w) + buf + off, gs_argv(i), n); off += n;
  }
  return E_OK;
}
u32 W(environ_sizes_get)(wasi_t *w, u32 n, u32 size) {
  CHECK(w, n, 4); CHECK(w, size, 4); st32(MEM(w), n, 0); st32(MEM(w), size, 0); return E_OK;
}
u32 W(environ_get)(wasi_t *w, u32 env, u32 buf) { (void)w; (void)env; (void)buf; return E_OK; }

/* ---- clocks and sleeping ---- */
static u64 clock_now(u32 id) { return id == 0 ? gs_realtime_ns() : gs_monotonic_ns(); }
u32 W(clock_res_get)(wasi_t *w, u32 id, u32 out) {
  if (id > 3) return E_INVAL;
  CHECK(w, out, 8); st64(MEM(w), out, id == 0 ? 1000ull : 1000000ull); return E_OK;
}
u32 W(clock_time_get)(wasi_t *w, u32 id, u64 precision, u32 out) {
  (void)precision;
  if (id > 3) return E_INVAL;
  CHECK(w, out, 8); st64(MEM(w), out, clock_now(id)); return E_OK;
}

/* Subscription (48 bytes): userdata u64 @0, tag u8 @8 (0 clock, 1 fd_read, 2 fd_write),
 *   clock: id u32 @16, timeout u64 @24, precision u64 @32, flags u16 @40 (1 = absolute time); fd: fd u32 @16.
 * Event (32 bytes): userdata u64 @0, error u16 @8, type u8 @10, fd_readwrite: nbytes u64 @16, flags u16 @24. */
static u64 sub_wait(const u8 *s, u64 now_mono) {
  u8 tag = s[8];
  if (tag == 0) {
    u32 id = ld32(s, 16); u64 t = ld64(s, 24);
    if (ld16(s, 40) & 1) { u64 base = id == 0 ? gs_realtime_ns() : now_mono; return t > base ? t - base : 0; }
    return t;
  }
  if (tag == 2 && (ld32(s, 16) == 1 || ld32(s, 16) == 2)) return 0;  /* stdout/stderr: always writable */
  return UINT64_MAX;                                                  /* stdin and other fds: never ready */
}
u32 W(poll_oneoff)(wasi_t *w, u32 in, u32 out, u32 nsubs, u32 nevents) {
  u32 i, n = 0; u64 now, best = UINT64_MAX;
  if (nsubs == 0) return E_INVAL;
  CHECK(w, in, (u64)nsubs * 48); CHECK(w, out, (u64)nsubs * 32); CHECK(w, nevents, 4);
  now = gs_monotonic_ns();
  for (i = 0; i < nsubs; i++) { u64 t = sub_wait(MEM(w) + in + 48 * i, now); if (t < best) best = t; }
  if (best == UINT64_MAX) { st32(MEM(w), nevents, 0); return E_OK; }  /* nothing can fire */
  if (best > 0) gs_sleep_ns(best);
  for (i = 0; i < nsubs; i++) {
    const u8 *s = MEM(w) + in + 48 * i; u8 *e;
    if (sub_wait(s, now) > best) continue;
    e = MEM(w) + out + 32 * n++;
    memset(e, 0, 32); memcpy(e, s, 8); e[10] = s[8];
    if (s[8] == 2) st64(e, 16, 4096);
  }
  st32(MEM(w), nevents, n); return E_OK;
}
u32 W(sched_yield)(wasi_t *w) { (void)w; return E_OK; }

/* ---- stdio ---- */
static u32 iov_io(wasi_t *w, u32 fd, u32 iovs, u32 n, u32 done, int write) {
  u32 i, total = 0;
  CHECK(w, iovs, (u64)n * 8); CHECK(w, done, 4);
  for (i = 0; i < n && write; i++) {
    u32 p = ld32(MEM(w), iovs + 8 * i), l = ld32(MEM(w), iovs + 8 * i + 4);
    CHECK(w, p, l); gs_out((int)fd, MEM(w) + p, l); total += l;
  }
  st32(MEM(w), done, total); return E_OK;   /* reads: stdin is at end of file */
}
u32 W(fd_write)(wasi_t *w, u32 fd, u32 iovs, u32 n, u32 nw) {
  if (fd != 1 && fd != 2) return E_BADF;
  return iov_io(w, fd, iovs, n, nw, 1);
}
u32 W(fd_read)(wasi_t *w, u32 fd, u32 iovs, u32 n, u32 nr) {
  if (fd != 0) return E_BADF;
  return iov_io(w, fd, iovs, n, nr, 0);
}
u32 W(fd_pwrite)(wasi_t *w, u32 fd, u32 iovs, u32 n, u64 off, u32 nw) {
  (void)w; (void)iovs; (void)n; (void)off; (void)nw; return STDIO(fd) ? E_SPIPE : E_BADF;
}
u32 W(fd_pread)(wasi_t *w, u32 fd, u32 iovs, u32 n, u64 off, u32 nr) {
  (void)w; (void)iovs; (void)n; (void)off; (void)nr; return STDIO(fd) ? E_SPIPE : E_BADF;
}
u32 W(fd_seek)(wasi_t *w, u32 fd, u64 off, u32 whence, u32 out) {
  (void)w; (void)off; (void)whence; (void)out; return STDIO(fd) ? E_SPIPE : E_BADF;
}
u32 W(fd_tell)(wasi_t *w, u32 fd, u32 out) { (void)w; (void)out; return STDIO(fd) ? E_SPIPE : E_BADF; }
u32 W(fd_close)(wasi_t *w, u32 fd) { (void)w; return STDIO(fd) ? E_OK : E_BADF; }
u32 W(fd_sync)(wasi_t *w, u32 fd) { (void)w; return STDIO(fd) ? E_OK : E_BADF; }
u32 W(fd_datasync)(wasi_t *w, u32 fd) { (void)w; return STDIO(fd) ? E_OK : E_BADF; }
u32 W(fd_fdstat_get)(wasi_t *w, u32 fd, u32 out) {
  if (!STDIO(fd)) return E_BADF;
  CHECK(w, out, 24);
  memset(MEM(w) + out, 0, 24); MEM(w)[out] = 2;   /* character device */
  st64(MEM(w), out + 8, ~0ull); st64(MEM(w), out + 16, ~0ull); return E_OK;
}
u32 W(fd_fdstat_set_flags)(wasi_t *w, u32 fd, u32 flags) { (void)w; (void)flags; return STDIO(fd) ? E_OK : E_BADF; }
u32 W(fd_fdstat_set_rights)(wasi_t *w, u32 fd, u64 b, u64 i) { (void)w; (void)b; (void)i; return STDIO(fd) ? E_OK : E_BADF; }
u32 W(fd_filestat_get)(wasi_t *w, u32 fd, u32 out) {
  if (!STDIO(fd)) return E_BADF;
  CHECK(w, out, 64); memset(MEM(w) + out, 0, 64); MEM(w)[out + 16] = 2; return E_OK;
}
u32 W(fd_prestat_get)(wasi_t *w, u32 fd, u32 out) { (void)w; (void)fd; (void)out; return E_BADF; }  /* no preopens */
u32 W(fd_prestat_dir_name)(wasi_t *w, u32 fd, u32 p, u32 n) { (void)w; (void)fd; (void)p; (void)n; return E_BADF; }

/* ---- not implemented yet: files, directories, sockets ---- */
u32 W(fd_advise)(wasi_t *w, u32 fd, u64 o, u64 l, u32 a) { (void)w; (void)fd; (void)o; (void)l; (void)a; return E_NOSYS; }
u32 W(fd_allocate)(wasi_t *w, u32 fd, u64 o, u64 l) { (void)w; (void)fd; (void)o; (void)l; return E_NOSYS; }
u32 W(fd_filestat_set_size)(wasi_t *w, u32 fd, u64 s) { (void)w; (void)fd; (void)s; return E_NOSYS; }
u32 W(fd_filestat_set_times)(wasi_t *w, u32 fd, u64 a, u64 m, u32 f) { (void)w; (void)fd; (void)a; (void)m; (void)f; return E_NOSYS; }
u32 W(fd_readdir)(wasi_t *w, u32 fd, u32 b, u32 l, u64 c, u32 o) { (void)w; (void)fd; (void)b; (void)l; (void)c; (void)o; return E_NOSYS; }
u32 W(fd_renumber)(wasi_t *w, u32 a, u32 b) { (void)w; (void)a; (void)b; return E_NOSYS; }
u32 W(path_create_directory)(wasi_t *w, u32 fd, u32 p, u32 l) { (void)w; (void)fd; (void)p; (void)l; return E_NOSYS; }
u32 W(path_filestat_get)(wasi_t *w, u32 fd, u32 f, u32 p, u32 l, u32 o) { (void)w; (void)fd; (void)f; (void)p; (void)l; (void)o; return E_NOSYS; }
u32 W(path_filestat_set_times)(wasi_t *w, u32 fd, u32 f, u32 p, u32 l, u64 a, u64 m, u32 ff) {
  (void)w; (void)fd; (void)f; (void)p; (void)l; (void)a; (void)m; (void)ff; return E_NOSYS; }
u32 W(path_link)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e, u32 f, u32 g) {
  (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; (void)f; (void)g; return E_NOSYS; }
u32 W(path_open)(wasi_t *w, u32 fd, u32 df, u32 p, u32 l, u32 of, u64 rb, u64 ri, u32 ff, u32 out) {
  (void)w; (void)fd; (void)df; (void)p; (void)l; (void)of; (void)rb; (void)ri; (void)ff; (void)out; return E_NOSYS; }
u32 W(path_readlink)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e, u32 f) {
  (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; (void)f; return E_NOSYS; }
u32 W(path_remove_directory)(wasi_t *w, u32 fd, u32 p, u32 l) { (void)w; (void)fd; (void)p; (void)l; return E_NOSYS; }
u32 W(path_rename)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e, u32 f) {
  (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; (void)f; return E_NOSYS; }
u32 W(path_symlink)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e) { (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; return E_NOSYS; }
u32 W(path_unlink_file)(wasi_t *w, u32 fd, u32 p, u32 l) { (void)w; (void)fd; (void)p; (void)l; return E_NOSYS; }
u32 W(sock_accept)(wasi_t *w, u32 fd, u32 f, u32 o) { (void)w; (void)fd; (void)f; (void)o; return E_NOSYS; }
u32 W(sock_recv)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e, u32 f) {
  (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; (void)f; return E_NOSYS; }
u32 W(sock_send)(wasi_t *w, u32 a, u32 b, u32 c, u32 d, u32 e) { (void)w; (void)a; (void)b; (void)c; (void)d; (void)e; return E_NOSYS; }
u32 W(sock_shutdown)(wasi_t *w, u32 fd, u32 how) { (void)w; (void)fd; (void)how; return E_NOSYS; }
u32 W(proc_raise)(wasi_t *w, u32 sig) { (void)w; (void)sig; return E_NOSYS; }

/* ---- random and exit ---- */
u32 W(random_get)(wasi_t *w, u32 buf, u32 len) { CHECK(w, buf, len); gs_random(MEM(w) + buf, len); return E_OK; }

static jmp_buf g_exit_jmp;
static volatile int g_exit_code;
void W(proc_exit)(wasi_t *w, u32 code) { (void)w; g_exit_code = (int)code; longjmp(g_exit_jmp, 1); }

/* ---- the "symbian" module (Go package gosym/symbian) ---- */
void w2c_symbian_log(sym_t *s, u32 p, u32 n) {
  if ((u64)p + n <= s->mem->size) gs_log(s->mem->data + p, n);
}
u32 w2c_symbian_ticks(sym_t *s) { (void)s; return gs_ticks_ms(); }

/* ---- run ---- */
int gosym_run(void) {
  static w2c_app inst; static wasi_t wasi; static sym_t sym;
  wasm_rt_init();
  GOSYM_INSTANTIATE(&inst, &wasi, &sym);
  wasi.mem = sym.mem = w2c_app_memory(&inst);
  if (setjmp(g_exit_jmp) == 0) {
    wasm_rt_trap_t trap = (wasm_rt_trap_t)wasm_rt_try(g_wasm_rt_jmp_buf);
    if (trap == WASM_RT_TRAP_NONE) { w2c_app_0x5Fstart(&inst); g_exit_code = 0; }
    else { say(2, "\ngosym: trap: "); say(2, wasm_rt_strerror(trap)); say(2, "\n"); g_exit_code = 128 + (int)trap; }
  }
  wasm2c_app_free(&inst); wasm_rt_free();
  return g_exit_code;
}

#ifndef __SYMBIAN32__
/* ---- PC side: the same program as a native process (gosym host) ---- */
#include <stdio.h>
#include <stdlib.h>
#include <time.h>
static int h_argc; static char **h_argv;
void gs_out(int fd, const unsigned char *p, unsigned n) { FILE *f = fd == 2 ? stderr : stdout; fwrite(p, 1, n, f); fflush(f); }
void gs_log(const unsigned char *p, unsigned n) { fprintf(stderr, "[symbian.Log] %.*s\n", (int)n, (const char *)p); }
static u64 ts(clockid_t c) { struct timespec t; clock_gettime(c, &t); return (u64)t.tv_sec * 1000000000ull + (u64)t.tv_nsec; }
unsigned long long gs_realtime_ns(void) { return ts(CLOCK_REALTIME); }
unsigned long long gs_monotonic_ns(void) { return ts(CLOCK_MONOTONIC); }
void gs_sleep_ns(unsigned long long ns) { struct timespec t; t.tv_sec = (time_t)(ns / 1000000000ull); t.tv_nsec = (long)(ns % 1000000000ull); nanosleep(&t, NULL); }
void gs_random(unsigned char *p, unsigned n) { FILE *f = fopen("/dev/urandom", "rb"); if (!f || fread(p, 1, n, f) != n) abort(); fclose(f); }
unsigned gs_ticks_ms(void) { return (unsigned)(gs_monotonic_ns() / 1000000ull); }
int gs_argc(void) { return h_argc; }
const char *gs_argv(int i) { return i == 0 ? GOSYM_NAME : h_argv[i]; }
int main(int argc, char **argv) { h_argc = argc; h_argv = argv; return gosym_run(); }
#endif
