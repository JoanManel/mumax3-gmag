#!/usr/bin/env python3
"""Compare only the small S4 fixture; no arbitrary result-tree execution."""
import argparse
import json
import math
from pathlib import Path

MAX_BYTES = 2 * 1024 * 1024

def read(path):
    if path.stat().st_size > MAX_BYTES:
        raise ValueError(f"oversized fixture: {path.name}")
    return path.read_text(encoding="ascii").splitlines()

def finite(tokens):
    values = [float(x) for x in tokens]
    if not all(math.isfinite(x) for x in values):
        raise ValueError("nonfinite scientific value")
    return values

def ovf(path, components):
    lines = read(path)
    if not lines or lines[0].lower() != "# oommf ovf 2.0":
        raise ValueError("expected OVF2")
    start = lines.index("# Begin: Data Text")
    end = lines.index("# End: Data Text", start + 1)
    if lines[end + 1:] != ["# End: Segment"]:
        raise ValueError("unexpected OVF trailer")
    header = {}
    for line in lines[1:start]:
        key, sep, value = line.lstrip("# ").partition(":")
        if sep and key.lower() in {"xnodes", "ynodes", "znodes", "valuedim",
                                   "xstepsize", "ystepsize", "zstepsize"}:
            if key.lower() in header:
                raise ValueError("duplicate OVF geometry")
            header[key.lower()] = float(value)
    expected = dict(xnodes=32, ynodes=16, znodes=1, valuedim=components,
                    xstepsize=5e-9, ystepsize=5e-9, zstepsize=5e-9)
    if header != expected:
        raise ValueError(f"unexpected mesh: {header}")
    rows = [finite(line.split()) for line in lines[start + 1:end]]
    if len(rows) != 512 or any(len(row) != components for row in rows):
        raise ValueError("invalid OVF shape")
    return [v for row in rows for v in row]

def table(path):
    lines = read(path)
    if not lines or lines[0].split("\t") != ["# t (s)", "mx (1)", "my (1)", "mz (1)"]:
        raise ValueError("invalid table header")
    rows = [finite(line.split()) for line in lines[1:] if line.strip()]
    if len(rows) != 2 or any(len(r) != 4 for r in rows):
        raise ValueError("expected two t,mx,my,mz rows")
    if abs(rows[0][0]) > 1e-16 or abs(rows[1][0] - 1e-10) > 1e-15:
        raise ValueError("unexpected sample times")
    return lines[0], rows

def compare(a, b, atol=2e-5, rtol=2e-4):
    if not (math.isfinite(atol) and math.isfinite(rtol) and 0 <= atol <= 1e-3 and 0 <= rtol <= 1e-2):
        raise ValueError("invalid tolerances")
    metrics = {}
    def metric(name, x, y, absolute, relative):
        if len(x) != len(y):
            raise ValueError("length mismatch")
        errors = [abs(u-v) for u, v in zip(x, y)]
        passed = all(d <= absolute + relative*max(abs(u), abs(v)) for d, u, v in zip(errors, x, y))
        metrics[name] = dict(passed=passed, count=len(x), max_abs=max(errors),
                             rms=math.sqrt(sum(d*d for d in errors)/len(errors)))
    ga, gb = ovf(a/"geometry.ovf", 1), ovf(b/"geometry.ovf", 1)
    if any(v not in (0, 1) for v in ga+gb) or sum(ga)!=256 or sum(gb)!=256:
        raise ValueError("expected half-filled binary geometry")
    metric("geometry", ga, gb, 0, 0)
    for name in ("initial", "final"):
        va, vb = ovf(a/(name+".ovf"), 3), ovf(b/(name+".ovf"), 3)
        for label, field, geom in (("a", va, ga), ("b", vb, gb)):
            # Compare magnetization only inside; outside is not a physical spin.
            norms = [math.sqrt(sum(v*v for v in field[3*i:3*i+3])) for i,g in enumerate(geom) if g]
            metric(name+"_norm_"+label, norms, [1.0]*len(norms), 2e-5, 0)
            if name == "initial":
                inside = [v for i,g in enumerate(geom) if g for v in field[3*i:3*i+3]]
                metric("initial_direction_"+label, inside, [1.,0.,0.]*256, 2e-5, 0)
        metric(name, [v for i,g in enumerate(ga) if g for v in va[3*i:3*i+3]],
               [v for i,g in enumerate(gb) if g for v in vb[3*i:3*i+3]], atol, rtol)
    ha, ta = table(a/"table.txt")
    hb, tb = table(b/"table.txt")
    if ha != hb:
        raise ValueError("different table columns")
    metric("table_time", [r[0] for r in ta], [r[0] for r in tb], 1e-15, 0)
    metric("table_m", [v for r in ta for v in r[1:]], [v for r in tb for v in r[1:]], atol, rtol)
    return dict(passed=all(m["passed"] for m in metrics.values()), atol=atol, rtol=rtol, metrics=metrics)

if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("reference", type=Path)
    p.add_argument("candidate", type=Path)
    p.add_argument("--atol", type=float, default=2e-5)
    p.add_argument("--rtol", type=float, default=2e-4)
    args = p.parse_args()
    try:
        result = compare(args.reference, args.candidate, args.atol, args.rtol)
    except (OSError, ValueError, OverflowError) as error:
        print(json.dumps({"passed": False, "error": str(error)}))
        raise SystemExit(2)
    print(json.dumps(result, indent=2, sort_keys=True, allow_nan=False))
    raise SystemExit(0 if result["passed"] else 1)
