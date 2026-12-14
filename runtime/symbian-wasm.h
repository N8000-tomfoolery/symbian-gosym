#pragma once
/* gosym: Symbian settings for the wasm2c runtime. wasm-rt.h includes this file (gosym patches it in). */

/* Open C declares sigsetjmp/siglongjmp but libc.dso does not export them. */
#include <setjmp.h>
#define sigsetjmp(b, s) setjmp(b)
#define siglongjmp(b, v) longjmp(b, v)

/* wasm2c reads and writes linear memory with memcpy (wasm_rt_memcpy) because wasm addresses need not be
 * aligned. ARMv5 has no unaligned loads, so GCC cannot inline those memcpy calls: every wasm memory access
 * became a call into Open C's memcpy (92,254 call sites in a full Go program; TinyGo sort 130x slower than
 * native in qembian). Go's data is nearly always aligned: use plain loads and stores then, memcpy otherwise.
 * gosym points wasm_rt_memcpy here when it patches wasm-rt.h. */
#include <stddef.h>
#include <stdint.h>
#include <string.h>
static inline __attribute__((always_inline)) void *gosym_wasm_memcpy(void *d, const void *s, size_t n) {
  uintptr_t a = (uintptr_t)d | (uintptr_t)s;
  switch (n) {
    case 1: *(uint8_t *)d = *(const uint8_t *)s; return d;
    case 2: if (!(a & 1)) { *(uint16_t *)d = *(const uint16_t *)s; return d; } break;
    case 4: if (!(a & 3)) { *(uint32_t *)d = *(const uint32_t *)s; return d; } break;
    case 8: if (!(a & 3)) { ((uint32_t *)d)[0] = ((const uint32_t *)s)[0]; ((uint32_t *)d)[1] = ((const uint32_t *)s)[1]; return d; } break;
  }
  return memcpy(d, s, n);
}

/* The worker thread has 80 KB of stack (the kernel maximum, PP::MaxUserThreadStack). wasm2c counts wasm call
 * depth and traps ("call stack exhausted") at this limit, before the native stack overflows. The default (500)
 * is too deep for 80 KB. Go keeps goroutine stacks in linear memory, so this matters mostly for TinyGo. */
#ifndef WASM_RT_MAX_CALL_STACK_DEPTH
#define WASM_RT_MAX_CALL_STACK_DEPTH 200
#endif
