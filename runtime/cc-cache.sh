#!/usr/bin/env bash
# gosym: compiler wrapper for symdev (SYMDEV_GXX) that caches object files.
# symdev compiles every source on every build; the C of a full Go program takes about 2.5 minutes.
# Key: the flags (without -o) plus the preprocessed source, so a change in any header also misses.
# Environment: GOSYM_REAL_CC (the real g++), GOSYM_OBJ_CACHE (cache directory).
real=${GOSYM_REAL_CC:?GOSYM_REAL_CC not set}
cache=${GOSYM_OBJ_CACHE:?GOSYM_OBJ_CACHE not set}

out=""; key_args=(); pp_args=(); skip=0; compile=0
for a in "$@"; do
  if [ $skip = 1 ]; then out=$a; skip=0; continue; fi
  case $a in
    -o) skip=1;;
    -c) compile=1; key_args+=("$a"); pp_args+=(-E);;
    *) key_args+=("$a"); pp_args+=("$a");;
  esac
done
[ $compile = 1 ] && [ -n "$out" ] || exec "$real" "$@"

key=$( { printf '%s\n' "${key_args[@]}"; "$real" "${pp_args[@]}" -o - 2>/dev/null || echo "no-preprocess-$$-$RANDOM"; } \
       | sha256sum | cut -c1-40)
if [ -f "$cache/$key.o" ]; then
  cp "$cache/$key.o" "$out" && touch "$cache/$key.o" && exit 0
fi
"$real" "$@" || exit $?
mkdir -p "$cache" && cp "$out" "$cache/$key.o.$$" && mv "$cache/$key.o.$$" "$cache/$key.o"
# Keep the 30 most recently used objects.
ls -t "$cache"/*.o 2>/dev/null | tail -n +31 | xargs -r rm -f
exit 0
