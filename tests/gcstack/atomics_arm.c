//go:build arm
/* 4- and 8-byte atomics for armv5 under qemu-arm (no ldrexd; TinyGo calls the __sync helpers): single-threaded
   stand-ins, as gosym's runtime has them on the phone. */
typedef unsigned long long u64;
u64 gs_cas8(volatile u64 *p, u64 o, u64 n) __asm__("__sync_val_compare_and_swap_8");
u64 gs_tas8(volatile u64 *p, u64 v) __asm__("__sync_lock_test_and_set_8");
u64 gs_faa8(volatile u64 *p, u64 v) __asm__("__sync_fetch_and_add_8");
u64 gs_cas8(volatile u64 *p, u64 o, u64 n) { u64 c = *p; if (c == o) *p = n; return c; }
u64 gs_tas8(volatile u64 *p, u64 v) { u64 o = *p; *p = v; return o; }
u64 gs_faa8(volatile u64 *p, u64 v) { u64 o = *p; *p = o + v; return o; }
typedef unsigned int u32;
u32 gs_cas4(volatile u32 *p, u32 o, u32 n) __asm__("__sync_val_compare_and_swap_4");
u32 gs_tas4(volatile u32 *p, u32 v) __asm__("__sync_lock_test_and_set_4");
u32 gs_faa4(volatile u32 *p, u32 v) __asm__("__sync_fetch_and_add_4");
u32 gs_cas4(volatile u32 *p, u32 o, u32 n) { u32 c = *p; if (c == o) *p = n; return c; }
u32 gs_tas4(volatile u32 *p, u32 v) { u32 o = *p; *p = v; return o; }
u32 gs_faa4(volatile u32 *p, u32 v) { u32 o = *p; *p = o + v; return o; }
