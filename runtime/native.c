/* gosym: the native TinyGo backend (compiler = "tinygo-native").
 *
 * TinyGo compiles the program for armv5-unknown-linux-musleabi (soft float, the Symbian EABI) with its own
 * conservative GC and the cooperative "tasks" scheduler, into one ARM object. Its Linux runtime calls a few
 * libc functions; this file supplies those that Open C does not have or that must behave differently on
 * Symbian. The rest (memcpy, strlen, ...) comes from Open C. e32glue.cpp (shared with the wasm backend)
 * gives the worker thread, the console and the gs_* platform functions.
 *
 * Link: the ld wrapper adds TinyGo's app.o, its two ARM assembly files and --wrap=write (GOSYM_EXTRA_OBJS,
 * GOSYM_LDFLAGS), so stdout/stderr reach the console and other descriptors reach Open C's write. */
#include <stddef.h>
#include <stdint.h>
#include <string.h>
#include <stdlib.h>
#include <stdio.h>     /* rename */
#include <setjmp.h>
#include <errno.h>
#include <fcntl.h>
#include <sys/stat.h>
#include <utime.h>     /* utime: os.Chtimes (utimensat) */
#include "gosym-config.h"
#include "gosym-host.h"

extern int main(int argc, char **argv);     /* TinyGo's runtime entry (runtime_unix.go) */

/* ---- exit and abort return to gosym_run ---- */
static jmp_buf g_exit_jmp;
static volatile int g_exit_code;

void exit(int code) { g_exit_code = code; longjmp(g_exit_jmp, 1); }
void abort(void) {
  static const char m[] = "\ngosym: abort\n";
  gs_out(2, (const unsigned char *)m, sizeof m - 1);
  g_exit_code = 134; longjmp(g_exit_jmp, 1);
}
int raise(int sig) { (void)sig; return -1; }
void tinygo_register_fatal_signals(void) {}

/* ---- output: fd 1 and 2 to the console and the debug log; others to Open C ---- */
typedef int ssize_t_;
extern ssize_t_ __real_write(int fd, const void *buf, size_t n);
ssize_t_ __wrap_write(int fd, const void *buf, size_t n) {
  if (fd == 1 || fd == 2) { gs_out(fd, (const unsigned char *)buf, (unsigned)n); return (ssize_t_)n; }
  return __real_write(fd, buf, n);
}

/* ---- environment: empty ---- */
static char *g_no_env[1] = { 0 };
char **environ = g_no_env;

/* ---- Linux system calls (from native_svc.S). Go's syscall package makes raw system calls; TinyGo turns
 * them into "svc #0", which gosym redirects here. Numbers: Linux ARM EABI. Return value: the result, or a
 * negative errno. Unknown calls return -ENOSYS and are logged once (gosym log: linux syscall N). ---- */
/* Open C (BSD-style) functions; unistd.h is left out because this file defines its own exit/abort/write. */
extern int read(int fd, void *buf, size_t n);
extern int close(int fd);
extern off_t lseek(int fd, off_t off, int whence);
extern int unlink(const char *path);
extern int rmdir(const char *path);
extern int fsync(int fd);
extern int ftruncate(int fd, off_t len);
enum { L_EIO = 5, L_EBADF = 9, L_ENOTTY = 25, L_ESPIPE = 29, L_ENAMETOOLONG = 36, L_ENOSYS = 38, L_ENOTEMPTY = 39 };
enum {
  SYS_exit = 1, SYS_read = 3, SYS_write = 4, SYS_close = 6, SYS_getpid = 20, SYS_ioctl = 54, SYS__llseek = 140,
  SYS_sched_yield = 158, SYS_nanosleep = 162, SYS_fstat64 = 197, SYS_fcntl64 = 221, SYS_gettid = 224,
  SYS_exit_group = 248, SYS_clock_gettime = 263, SYS_openat = 322, SYS_mkdirat = 323, SYS_fstatat64 = 327,
  SYS_unlinkat = 328, SYS_renameat = 329, SYS_getrandom = 384, SYS_clock_gettime64 = 403, SYS_getdents64 = 217,
  SYS_fsync = 118, SYS_pread64 = 180, SYS_pwrite64 = 181, SYS_ftruncate64 = 194, SYS_utimensat = 348, SYS_truncate64 = 193
};
#define URANDOM_FD 0x7ffffff0   /* pseudo descriptor: reads come from gs_random (TRandom) */

/* ---- directories: Open C's open() does not open a directory, so openat of a directory gives a pseudo
 * descriptor DIR_FD0 + i over opendir(); getdents64 fills Linux dirent64 records from readdir(). ---- */
static long lerr(void);
struct gs_ocdirent { uint32_t d_fileno; uint16_t d_reclen; uint8_t d_type; uint8_t d_namlen; char d_name[256]; };
extern void *opendir(const char *path);
extern struct gs_ocdirent *readdir(void *dir);
extern int closedir(void *dir);
#define DIR_FD0 0x7fffff00
#define MAX_DIRS 16
static struct { void *dir; struct gs_ocdirent *pending; } g_dirs[MAX_DIRS];
static int dir_index(long fd) {
  long i = fd - DIR_FD0;
  return (i >= 0 && i < MAX_DIRS && g_dirs[i].dir) ? (int)i : -1;
}
static long dir_open(const char *path) {
  int i;
  for (i = 0; i < MAX_DIRS; i++)
    if (!g_dirs[i].dir) {
      void *d = opendir(path);
      if (!d) return lerr();
      g_dirs[i].dir = d; g_dirs[i].pending = 0;
      return DIR_FD0 + i;
    }
  return -24;   /* EMFILE */
}
/* Linux struct linux_dirent64: ino (8), off (8), reclen (2), type (1), name + NUL, padded to 8. */
static long dir_getdents(int i, unsigned char *buf, unsigned long len) {
  unsigned long n = 0;
  for (;;) {
    struct gs_ocdirent *e = g_dirs[i].pending ? g_dirs[i].pending : readdir(g_dirs[i].dir);
    unsigned nl, rl; uint64_t ino; int64_t off; uint16_t r16; uint8_t ty;
    g_dirs[i].pending = 0;
    if (!e) return (long)n;
    nl = e->d_namlen ? e->d_namlen : (unsigned)strlen(e->d_name);
    rl = (19 + nl + 1 + 7) & ~7u;
    if (n + rl > len) {
      if (n == 0) return -22;   /* EINVAL: buffer too small */
      g_dirs[i].pending = e;    /* readdir's buffer stays valid until the next readdir */
      return (long)n;
    }
    ino = e->d_fileno ? e->d_fileno : 1; off = (int64_t)(n + rl);
    r16 = (uint16_t)rl;
    ty = (e->d_type == 4 || e->d_type == 8) ? e->d_type : 0;   /* DT_DIR, DT_REG; else unknown: Go calls lstat */
    memset(buf + n, 0, rl);
    memcpy(buf + n, &ino, 8); memcpy(buf + n + 8, &off, 8); memcpy(buf + n + 16, &r16, 2); buf[n + 18] = ty;
    memcpy(buf + n + 19, e->d_name, nl);
    n += rl;
  }
}

/* Open C errno -> Linux errno: 1..34 are the same (both from V7 Unix); a few others differ. */
static long lerr(void) {
  int e = errno;
  if (e > 0 && e <= 34) return -e;
  if (e == ENAMETOOLONG) return -L_ENAMETOOLONG;
  if (e == ENOTEMPTY) return -L_ENOTEMPTY;
  return -L_EIO;
}
/* Linux ARM open flags -> Open C. */
static int oflags(long f) {
  int o = (int)(f & 3);                         /* O_RDONLY/O_WRONLY/O_RDWR are the same */
  if (f & 0100) o |= O_CREAT;
  if (f & 0200) o |= O_EXCL;
  if (f & 01000) o |= O_TRUNC;
  if (f & 02000) o |= O_APPEND;
  if (f & 04000) o |= O_NONBLOCK;
  return o;                                     /* O_CLOEXEC, O_LARGEFILE, O_DIRECTORY, O_NOCTTY: ignored */
}
/* Open C struct stat -> Go's syscall.Stat_t for linux/arm (104 bytes). */
static void lstat_out(const struct stat *s, unsigned char *d) {
  uint32_t u32; uint64_t u64; int32_t i32; int64_t i64;
  memset(d, 0, 104);
  u32 = (uint32_t)s->st_ino; memcpy(d + 12, &u32, 4);
  u32 = (uint32_t)s->st_mode; memcpy(d + 16, &u32, 4);
  u32 = 1; memcpy(d + 20, &u32, 4);                                        /* Nlink */
  i64 = (int64_t)s->st_size; memcpy(d + 48, &i64, 8);
  i32 = 4096; memcpy(d + 56, &i32, 4);                                     /* Blksize */
  i64 = ((int64_t)s->st_size + 511) / 512; memcpy(d + 64, &i64, 8);        /* Blocks */
  i32 = (int32_t)s->st_atimespec.tv_sec; memcpy(d + 72, &i32, 4); i32 = (int32_t)s->st_atimespec.tv_nsec; memcpy(d + 76, &i32, 4);
  i32 = (int32_t)s->st_mtimespec.tv_sec; memcpy(d + 80, &i32, 4); i32 = (int32_t)s->st_mtimespec.tv_nsec; memcpy(d + 84, &i32, 4);
  i32 = (int32_t)s->st_ctimespec.tv_sec; memcpy(d + 88, &i32, 4); i32 = (int32_t)s->st_ctimespec.tv_nsec; memcpy(d + 92, &i32, 4);
  u64 = (uint64_t)s->st_ino; memcpy(d + 96, &u64, 8);
}
static int is_stdio(long fd) { return fd >= 0 && fd <= 2; }
static void log_unknown(long nr) {
  static unsigned char seen[512];
  char m[48]; int i = 0; long v = nr; char d[12]; int k = 0;
  if (nr >= 0 && nr < 512) { if (seen[nr]) return; seen[nr] = 1; }
  memcpy(m, "linux syscall ", 14); i = 14;
  if (v < 0) { m[i++] = '-'; v = -v; }
  do { d[k++] = (char)('0' + v % 10); v /= 10; } while (v && k < 11);
  while (k) m[i++] = d[--k];
  memcpy(m + i, " -> ENOSYS", 10); i += 10;
  gs_log((const unsigned char *)m, (unsigned)i);
}
/* One startup line in the debug log: "LABEL 0xA +0xB". */
void gosym_stack_report(unsigned *size, unsigned *used);   /* Go, runtime/heap_gosym.go */
static void log_stack(unsigned used, unsigned size) {
  char m[80]; int i = 0; unsigned v[2]; int j;
  const char *t = "goroutine stacks: deepest use ";
  v[0] = used; v[1] = size;
  while (*t) m[i++] = *t++;
  for (j = 0; j < 2; j++) {
    char d[12]; int k = 0; unsigned x = v[j];
    do { d[k++] = (char)('0' + x % 10); x /= 10; } while (x);
    while (k) m[i++] = d[--k];
    t = j == 0 ? " of " : " bytes";
    while (*t) m[i++] = *t++;
  }
  gs_log((const unsigned char *)m, (unsigned)i);
}
static void log_range(const char *label, unsigned long a, unsigned long b) {
  char m[64]; int i = 0, k; const char *hx = "0123456789abcdef";
  while (*label && i < 30) m[i++] = *label++;
  m[i++] = ' '; m[i++] = '0'; m[i++] = 'x';
  for (k = 28; k >= 0; k -= 4) m[i++] = hx[(a >> k) & 15];
  m[i++] = ' '; m[i++] = '+'; m[i++] = '0'; m[i++] = 'x';
  for (k = 28; k >= 0; k -= 4) m[i++] = hx[(b >> k) & 15];
  gs_log((const unsigned char *)m, (unsigned)i);
}
struct ts64 { int64_t sec; int64_t nsec; };
struct ts32 { int32_t sec; int32_t nsec; };
long gosym_linux_syscall(long nr, long a0, long a1, long a2, long a3, long a4, long a5) {
  (void)a3; (void)a4; (void)a5;
  switch (nr) {
    case SYS_write:
      if (a0 == 1 || a0 == 2) { gs_out((int)a0, (const unsigned char *)a1, (unsigned)a2); return a2; }
      { int r = __real_write((int)a0, (const void *)a1, (size_t)a2); return r < 0 ? lerr() : r; }
    case SYS_read:
      if (a0 == 0) return 0;                                       /* stdin: end of file */
      if (a0 == URANDOM_FD) { gs_random((unsigned char *)a1, (unsigned)a2); return a2; }
      if (dir_index(a0) >= 0) return -21;                         /* EISDIR */
      { int r = read((int)a0, (void *)a1, (size_t)a2); return r < 0 ? lerr() : r; }
    case SYS_close:
      if (is_stdio(a0) || a0 == URANDOM_FD) return 0;
      { int i = dir_index(a0); if (i >= 0) { closedir(g_dirs[i].dir); g_dirs[i].dir = 0; g_dirs[i].pending = 0; return 0; } }
      return close((int)a0) < 0 ? lerr() : 0;
    case SYS_openat: {                                             /* (dirfd, path, flags, mode): dirfd ignored */
      const char *path = (const char *)a1; int fd;
      if (!strcmp(path, "/dev/urandom") || !strcmp(path, "/dev/random")) return URANDOM_FD;
      if (a2 & 040000) return dir_open(path);                     /* O_DIRECTORY */
      fd = open(path, oflags(a2), (int)a3);
      if (fd < 0) return lerr();
      if ((a2 & 3) == 0) {                                         /* Open C also opens a directory: list it instead */
        struct stat s;
        if (fstat(fd, &s) == 0 && S_ISDIR(s.st_mode)) { close(fd); return dir_open(path); }
      }
      return fd;
    }
    case SYS_fstat64: {
      struct stat s;
      if (is_stdio(a0) || a0 == URANDOM_FD) { memset((void *)a1, 0, 104); ((unsigned char *)a1)[17] = 0x20; return 0; }  /* S_IFCHR */
      if (dir_index(a0) >= 0) { uint32_t m = 040755; memset((void *)a1, 0, 104); memcpy((unsigned char *)a1 + 16, &m, 4); return 0; }
      if (fstat((int)a0, &s) < 0) return lerr();
      lstat_out(&s, (unsigned char *)a1); return 0;
    }
    case SYS_fstatat64: {                                          /* (dirfd, path, buf, flags) */
      struct stat s;
      if (stat((const char *)a1, &s) < 0) return lerr();
      lstat_out(&s, (unsigned char *)a2); return 0;
    }
    case SYS__llseek: {                                            /* (fd, off_hi, off_lo, result*, whence) */
      off_t r;
      if (is_stdio(a0) || a0 == URANDOM_FD) return -L_ESPIPE;
      if (dir_index(a0) >= 0) return -L_ESPIPE;
      r = lseek((int)a0, (off_t)(((uint64_t)(uint32_t)a1 << 32) | (uint32_t)a2), (int)a4);
      if (r < 0) return lerr();
      { int64_t v = (int64_t)r; memcpy((void *)a3, &v, 8); }
      return 0;
    }
    case SYS_getdents64: {                                         /* (fd, buf, len) */
      int i = dir_index(a0);
      if (i < 0) return -20;                                       /* ENOTDIR */
      return dir_getdents(i, (unsigned char *)a1, (unsigned long)a2);
    }
    case SYS_pread64: case SYS_pwrite64: {                         /* (fd, buf, n, 0, off_lo, off_hi): File.ReadAt/WriteAt */
      off_t cur, off = (off_t)(((uint64_t)(uint32_t)a5 << 32) | (uint32_t)a4); int r;
      if (is_stdio(a0) || a0 == URANDOM_FD || dir_index(a0) >= 0) return -L_ESPIPE;
      /* Open C has no pread: seek, transfer, put the position back (the Go file is not shared between threads) */
      if ((cur = lseek((int)a0, 0, 1)) < 0 || lseek((int)a0, off, 0) < 0) return lerr();
      r = nr == SYS_pread64 ? read((int)a0, (void *)a1, (size_t)a2) : __real_write((int)a0, (const void *)a1, (size_t)a2);
      { long e = r < 0 ? lerr() : 0; lseek((int)a0, cur, 0); return r < 0 ? e : r; }
    }
    case SYS_truncate64: {                                         /* (path, 0, len_lo, len_hi): os.Truncate, File.Truncate */
      int fd = open((const char *)a0, O_WRONLY), r;
      if (fd < 0) return lerr();
      r = ftruncate(fd, (off_t)(((uint64_t)(uint32_t)a3 << 32) | (uint32_t)a2));
      { long e = r < 0 ? lerr() : 0; close(fd); return e; }
    }
    case SYS_ftruncate64:                                          /* (fd, 0, len_lo, len_hi) */
      return ftruncate((int)a0, (off_t)(((uint64_t)(uint32_t)a3 << 32) | (uint32_t)a2)) < 0 ? lerr() : 0;
    case SYS_fsync:                                                /* File.Sync */
      if (is_stdio(a0) || a0 == URANDOM_FD || dir_index(a0) >= 0) return 0;
      return fsync((int)a0) < 0 ? lerr() : 0;
    case SYS_utimensat: {                                          /* (dirfd, path, ts[2], flags): os.Chtimes */
      /* Open C's utime sets the modification time (Symbian keeps one time per entry); the access time is
       * ignored. UTIME_OMIT ((1<<30)-2) for the modification time leaves it; UTIME_NOW ((1<<30)-1) or a null
       * ts sets it to now. */
      const struct ts32 *ts = (const struct ts32 *)a2; struct utimbuf u;
      if (!a1) return -L_EBADF;
      if (ts && ts[1].nsec == (1 << 30) - 2) return 0;
      if (!ts || ts[1].nsec == (1 << 30) - 1) return utime((const char *)a1, 0) < 0 ? lerr() : 0;
      u.actime = ts[0].sec; u.modtime = ts[1].sec;
      return utime((const char *)a1, &u) < 0 ? lerr() : 0;
    }
    case SYS_fcntl64: return 0;                                    /* F_GETFL/F_SETFD...: nothing to do */
    case SYS_ioctl: return -L_ENOTTY;
    case SYS_mkdirat: return mkdir((const char *)a1, (mode_t)a2) < 0 ? lerr() : 0;
    case SYS_unlinkat:                                             /* (dirfd, path, flags): 0x200 = AT_REMOVEDIR */
      return ((a2 & 0x200) ? rmdir((const char *)a1) : unlink((const char *)a1)) < 0 ? lerr() : 0;
    case SYS_renameat:                                             /* (olddirfd, old, newdirfd, new): dirfds ignored */
      return rename((const char *)a1, (const char *)a3) < 0 ? lerr() : 0;
    case SYS_exit: case SYS_exit_group: exit((int)a0); return 0;
    case SYS_getpid: case SYS_gettid: return 1;
    case SYS_sched_yield: return 0;
    case SYS_getrandom: gs_random((unsigned char *)a0, (unsigned)a1); return a1;
    case SYS_clock_gettime64: {
      unsigned long long ns = a0 == 0 ? gs_realtime_ns() : gs_monotonic_ns();
      struct ts64 *t = (struct ts64 *)a1; t->sec = (int64_t)(ns / 1000000000ull); t->nsec = (int64_t)(ns % 1000000000ull);
      return 0;
    }
    case SYS_clock_gettime: {
      unsigned long long ns = a0 == 0 ? gs_realtime_ns() : gs_monotonic_ns();
      struct ts32 *t = (struct ts32 *)a1; t->sec = (int32_t)(ns / 1000000000ull); t->nsec = (int32_t)(ns % 1000000000ull);
      return 0;
    }
    case SYS_nanosleep: {
      const struct ts32 *t = (const struct ts32 *)a0;
      gs_sleep_ns((unsigned long long)t->sec * 1000000000ull + (unsigned long long)t->nsec);
      return 0;
    }
    default:
      log_unknown(nr);
      return -L_ENOSYS;
  }
}

/* ---- heap: TinyGo maps one region (asking 1 GB and halving on failure) and grows inside it. The region is only
 * reserved here (a chunk with nothing committed, e32glue.cpp gs_heap_reserve); TinyGo commits up to its heap size
 * before it uses it (gs_heap_commit, tinygo-patches.sh patch 9). The region is capped at a quarter of heap_mb, as
 * when it was committed at once. ---- */
extern int gs_heap_mb;   /* e32glue.cpp: GOSYM_HEAP_MB, or background_heap_mb in the background */
void *mmap(void *addr, size_t len, int prot, int flags, int fd, long long off) {
  (void)addr; (void)prot; (void)flags; (void)fd; (void)off;
  if (len > ((size_t)gs_heap_mb << 20) / 4) return (void *)-1;
  {
    void *p = gs_heap_reserve((unsigned)len);
    if (!p) return (void *)-1;
    log_range("heap", (unsigned long)p, (unsigned long)len);
    return p;
  }
}

/* ---- time, random (libc calls of TinyGo's runtime) ---- */
int __clock_gettime64(int clk, struct ts64 *ts) {
  unsigned long long ns = clk == 0 ? gs_realtime_ns() : gs_monotonic_ns();
  ts->sec = (int64_t)(ns / 1000000000ull); ts->nsec = (int64_t)(ns % 1000000000ull);
  return 0;
}
long getrandom(void *buf, size_t len, unsigned flags) { (void)flags; gs_random((unsigned char *)buf, (unsigned)len); return (long)len; }

/* ---- one thread: atomics are plain operations, a futex wait is a sleep ---- */
/* LLVM calls these for atomics on ARMv5 (Linux provides them through kernel helpers). One thread and cooperative
 * goroutines: plain operations are atomic enough. */
#define GS_SYNC(N, T) \
  T __sync_lock_test_and_set_##N(volatile T *p, T v) { T o = *p; *p = v; return o; } \
  T __sync_val_compare_and_swap_##N(volatile T *p, T o, T n) { T c = *p; if (c == o) *p = n; return c; } \
  int __sync_bool_compare_and_swap_##N(volatile T *p, T o, T n) { if (*p == o) { *p = n; return 1; } return 0; } \
  T __sync_fetch_and_add_##N(volatile T *p, T v) { T o = *p; *p = o + v; return o; } \
  T __sync_fetch_and_sub_##N(volatile T *p, T v) { T o = *p; *p = o - v; return o; } \
  T __sync_fetch_and_or_##N(volatile T *p, T v) { T o = *p; *p = o | v; return o; } \
  T __sync_fetch_and_and_##N(volatile T *p, T v) { T o = *p; *p = o & v; return o; } \
  T __sync_fetch_and_xor_##N(volatile T *p, T v) { T o = *p; *p = o ^ v; return o; } \
  T __sync_add_and_fetch_##N(volatile T *p, T v) { return *p += v; } \
  T __sync_sub_and_fetch_##N(volatile T *p, T v) { return *p -= v; }
GS_SYNC(1, uint8_t)
GS_SYNC(2, uint16_t)
GS_SYNC(4, uint32_t)
GS_SYNC(8, uint64_t)
void __sync_synchronize(void) {}
void tinygo_futex_wait_timeout(uint32_t *addr, uint32_t cmp, uint64_t ns) { if (*addr == cmp) gs_sleep_ns(ns); }
void tinygo_futex_wait(uint32_t *addr, uint32_t cmp) { (void)addr; (void)cmp; }
void tinygo_futex_wake(uint32_t *addr) { (void)addr; }
void tinygo_futex_wake_all(uint32_t *addr) { (void)addr; }

/* ---- globals for the GC: TinyGo reads the ELF program headers at __ehdr_start and scans writable
 * PT_LOAD segments. Give it one segment: .data + .bss. ---- */
struct elf_hdr {
  uint32_t magic; uint8_t cls, data, ver, osabi, abiver, pad[7];
  uint16_t type, machine; uint32_t version; uintptr_t entry, phoff, shoff; uint32_t flags;
  uint16_t ehsize, phentsize, phnum, shentsize, shnum, shstrndx;
};
struct elf_phdr { uint32_t type; uintptr_t offset, vaddr, paddr, filesz, memsz; uint32_t flags; uintptr_t align; };
struct fake_elf { struct elf_hdr h; struct elf_phdr ph; };
struct fake_elf __ehdr_start;
/* The range comes from Symbian at run time (RProcess::GetMemoryInfo): symdev's E32 writer refuses a
 * relocation to the linker symbol _end (one past the image). */

static void fill_ehdr(void) {
  struct fake_elf *e = &__ehdr_start;
  memset(e, 0, sizeof *e);
  e->h.magic = 0x464c457f; e->h.cls = 1;
  e->h.phoff = offsetof(struct fake_elf, ph); e->h.phentsize = sizeof(struct elf_phdr); e->h.phnum = 1;
  e->ph.type = 1; e->ph.flags = 2 | 4;                       /* PT_LOAD, writable + readable */
  {
    unsigned long s, end;
    gs_data_range(&s, &end);
    e->ph.vaddr = s; e->ph.memsz = end - s;
    log_range("gc globals", s, end - s);
  }
}

/* ---- run ---- */
int gosym_run(void) {
  static char *argv[33];
  int i, n = gs_argc();
  if (n > 32) n = 32;
  for (i = 0; i < n; i++) argv[i] = (char *)gs_argv(i);
  argv[n] = 0;
  fill_ehdr();
  if (setjmp(g_exit_jmp) == 0) g_exit_code = main(n, argv);
  { /* the deepest goroutine stack use (README "Goroutine stacks"): "gosym log: goroutine stacks used 0x... of 0x..." */
    unsigned size = 0, used = 0;
    gosym_stack_report(&size, &used);
    if (size) log_stack(used, size);
  }
  return g_exit_code;
}
