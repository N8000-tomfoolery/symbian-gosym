@ gosym native backend: the target of TinyGo's Linux system calls.
@ TinyGo lowers syscall.Syscall* to an inline "svc #0" (number in r7, arguments in r0-r5). On Symbian, svc is
@ a Symbian kernel call, so gosym rewrites each one in the LLVM IR to "push {lr}; bl gosym_linux_svc; pop {lr}".
@ This stub keeps every register except r0 (the inline asm only declares r0 as output, r3 as clobbered) and
@ calls the C dispatcher: long gosym_linux_syscall(long nr, long a0, long a1, long a2, long a3, long a4, long a5).
	.syntax unified
	.arm
	.text
	.global gosym_linux_svc
	.type   gosym_linux_svc, %function
gosym_linux_svc:
	push    {r1-r12, lr}
	mov     r6, sp                  @ r6 is saved above; restores sp after the realignment
	bic     sp, sp, #7              @ AAPCS: 8-byte aligned stack at the call
	sub     sp, sp, #16
	str     r3, [sp, #0]            @ a3
	str     r4, [sp, #4]            @ a4
	str     r5, [sp, #8]            @ a5
	mov     r3, r2                  @ a2
	mov     r2, r1                  @ a1
	mov     r1, r0                  @ a0
	mov     r0, r7                  @ nr
	bl      gosym_linux_syscall
	mov     sp, r6
	pop     {r1-r12, pc}
	.size   gosym_linux_svc, .-gosym_linux_svc
