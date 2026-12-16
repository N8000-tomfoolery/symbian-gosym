; gosym: Go's min and max of float64 (llvm.minimum.f64, llvm.maximum.f64) for fpu = "vfp". LLVM 20 cannot select
; these intrinsics for ARM with VFP (any float ABI, ARMv6 and ARMv7: "Cannot select: setcc ... i64"); gosym replaces
; the calls in the IR with these functions (gosym, go_to_native). Semantics as the intrinsics and Go's spec: a NaN
; operand gives NaN; -0 is less than +0.
define internal double @gosym.fminimum(double %a, double %b) "target-cpu"="generic" "target-features"="+armv5te,+dsp,+fp64,+strict-align,+vfp2,+vfp2sp,-thumb-mode" {
  %nan = fcmp uno double %a, %b
  %lt = fcmp olt double %a, %b
  %gt = fcmp ogt double %a, %b
  %ai = bitcast double %a to i64
  %bi = bitcast double %b to i64
  %eqi = or i64 %ai, %bi           ; equal operands: the same bits, or +0 and -0 (min is -0)
  %eq = bitcast i64 %eqi to double
  %sum = fadd double %a, %b         ; a NaN operand: NaN
  %r1 = select i1 %gt, double %b, double %eq
  %r2 = select i1 %lt, double %a, double %r1
  %r = select i1 %nan, double %sum, double %r2
  ret double %r
}

define internal double @gosym.fmaximum(double %a, double %b) "target-cpu"="generic" "target-features"="+armv5te,+dsp,+fp64,+strict-align,+vfp2,+vfp2sp,-thumb-mode" {
  %nan = fcmp uno double %a, %b
  %lt = fcmp olt double %a, %b
  %gt = fcmp ogt double %a, %b
  %ai = bitcast double %a to i64
  %bi = bitcast double %b to i64
  %eqi = and i64 %ai, %bi          ; equal operands: the same bits, or +0 and -0 (max is +0)
  %eq = bitcast i64 %eqi to double
  %sum = fadd double %a, %b
  %r1 = select i1 %lt, double %b, double %eq
  %r2 = select i1 %gt, double %a, double %r1
  %r = select i1 %nan, double %sum, double %r2
  ret double %r
}
