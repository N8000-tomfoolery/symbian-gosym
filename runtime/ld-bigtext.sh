#!/usr/bin/env bash
# gosym: GNU ld wrapper for symdev (SYMDEV_LD).
# 1. Symbian links put .data at 0x400000, which leaves only ~4 MB for .text. Move .data to 0x1000000 for a big
#    EXE (the full Go runtime has ~8 MB of ARM code). symdev and the loader accept it (verified 2026-12-14).
# 2. GOSYM_EXTRA_OBJS (space-separated paths): objects symdev cannot build (TinyGo's app.o and assembly for the
#    native backend). They go right after symdev's own objects, before the libraries, so the libraries resolve
#    their symbols.
# 3. GOSYM_LDFLAGS (space-separated): extra flags, for example --wrap=write.
read -r -a extra <<< "${GOSYM_EXTRA_OBJS:-}"
read -r -a flags <<< "${GOSYM_LDFLAGS:-}"
args=(); last_obj=-1
for a in "$@"; do
  case $a in
    0x400000|0x00400000) args+=(0x1000000);;
    --Tdata=0x400000) args+=(--Tdata=0x1000000);;
    -Tdata=0x400000) args+=(-Tdata=0x1000000);;
    *) args+=("$a");;
  esac
  case $a in *.o) last_obj=$(( ${#args[@]} - 1 ));; esac
done
if [ ${#extra[@]} -gt 0 ]; then
  [ $last_obj -ge 0 ] || { echo "ld-bigtext.sh: no .o on the link line" >&2; exit 1; }
  args=("${args[@]:0:$((last_obj + 1))}" "${extra[@]}" "${args[@]:$((last_obj + 1))}")
fi
LD=${GOSYM_REAL_LD:?ld-bigtext.sh: GOSYM_REAL_LD (the real GCCE ld) is not set; gosym sets it}
# 4. GOSYM_DEBUG_ELF (a path): symdev links with --strip-debug. Link a second time without it and with this output
#    name: the same inputs give the same layout, so this ELF has the EXE's addresses plus the DWARF (for gdb).
if [ -n "${GOSYM_DEBUG_ELF:-}" ]; then
  dargs=(); skip=0
  for a in "${args[@]}"; do
    if [ $skip = 1 ]; then dargs+=("$GOSYM_DEBUG_ELF"); skip=0; continue; fi
    case $a in
      --strip-debug|-S) ;;
      -o) dargs+=(-o); skip=1;;
      *) dargs+=("$a");;
    esac
  done
  "$LD" "${flags[@]}" "${dargs[@]}" || echo "ld-bigtext.sh: the debug link failed (the EXE is not affected)" >&2
fi
exec "$LD" "${flags[@]}" "${args[@]}"
