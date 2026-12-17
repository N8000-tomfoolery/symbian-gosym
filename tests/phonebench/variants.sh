#!/usr/bin/env bash
# Build phonebench in code generation variants, each a separate app (own name, UID and menu icon), to compare them
# in clock time on the real 5800. Packages: build/variants/<v>/build/pb_<v>.sisx.
#   tests/phonebench/variants.sh [VARIANT...]        default: all
# Needs gosym's environment (GOSYM_HOME etc., e.g. the project's scripts/gosym-env.sh).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
gosym=${GOSYM_HOME:-$(cd "$here/../.." && pwd)}/gosym
# name  uid3        environment
all="base 0xe5800be1 -
tune 0xe5800be2 GOSYM_TUNE=arm1136jf-s
opts 0xe5800be3 GOSYM_OPT=s
soft 0xe5800be4 GOSYM_FPU=soft
v6 0xe5800be5 GOSYM_ARCH=armv6,GOSYM_LOWER_ATOMIC=1,GOSYM_TUNE=arm1136jf-s"
# The chain (main.go chainNext): each of these starts the next when it ends. v6 stays out: it crashes at start on the
# real 5800 (2026-12-17, cause not known yet).
chain="0xe5800be1, 0xe5800be2, 0xe5800be3, 0xe5800be4"
want=("$@")
while read -r v uid envs; do
  if [ ${#want[@]} -gt 0 ] && [[ " ${want[*]} " != *" $v "* ]]; then continue; fi
  d=$here/build/variants/$v
  mkdir -p "$d"
  cp "$here/main.go" "$here/go.sum" "$here/testkey-rsa2048.pem" "$d/"
  sed "s#=> ../../go/symbian#=> $(cd "$here/../../go/symbian" && pwd)#" "$here/go.mod" > "$d/go.mod"
  label=$v; [ "$envs" = - ] || label="$v ${envs//,/ }"
  printf 'package main\n\nconst (\n\tappName = "pb_%s"\n\tvariant = "%s"\n\tselfUID = %s\n)\n\nvar chain = []uint32{%s}\n' \
    "$v" "$label" "$uid" "$chain" > "$d/variant.go"
  sed -e "s/^name = .*/name = \"pb_$v\"/" -e "s/^uid3 = .*/uid3 = \"$uid\"/" "$here/gosym.toml" > "$d/gosym.toml"
  e=(); [ "$envs" = - ] || IFS=, read -ra e <<< "$envs"
  echo "== $v: ${e[*]:-default}"
  env "${e[@]}" "$gosym" package "$d"
done <<< "$all"
