#!/usr/bin/env python3
"""Compare phonebench result files (C:\\Data\\gobench\\pb_<variant>.txt, fetched with MTP).

    compare.py pb_base.txt pb_tune.txt ...      the first file is the reference

Per item and variant: the median over the runs in the file (each run's "min" column: its fastest batch), and the
change against the reference in percent (negative = faster). Uses only runs that have a "total" line (complete).
"""
import re
import statistics
import sys


def runs(path):
    out, cur = [], None
    for line in open(path, encoding="utf-8", errors="replace"):
        if line.startswith("phonebench "):
            cur = {}
        elif cur is not None and line.startswith("total "):
            out.append(cur)
            cur = None
        elif cur is not None:
            m = re.match(r"(.+?)\s+([0-9.]+)\s+([0-9.]+) ms\s+(\d+)$", line.rstrip())
            if m:
                cur[m.group(1).strip()] = float(m.group(2))
    return out


def main():
    files = sys.argv[1:]
    if not files:
        sys.exit(__doc__)
    data = []
    for f in files:
        r = runs(f)
        name = re.sub(r"^.*?pb_|\.txt$", "", f)
        data.append((name, r))
    items = [k for k in data[0][1][0]] if data[0][1] else []
    head = "%-30s" % "item (ms, median of run mins)"
    for name, r in data:
        head += " %16s" % ("%s n=%d" % (name, len(r)))
    print(head)
    for it in items:
        ref = None
        row = "%-30s" % it
        for i, (name, r) in enumerate(data):
            v = [x[it] for x in r if it in x]
            if not v:
                row += " %16s" % "-"
                continue
            med = statistics.median(v)
            spread = (max(v) - min(v)) / med * 100 if len(v) > 1 else 0
            if i == 0:
                ref = med
                row += " %9.3f (±%2.0f%%)" % (med, spread / 2)
            else:
                row += " %9.3f %+5.1f%%" % (med, (med / ref - 1) * 100 if ref else 0)
        print(row)


if __name__ == "__main__":
    main()
