#!/usr/bin/env python3
"""Create a fresh public synthetic scientific fixture, never submit a job."""
import argparse
import hashlib
import json
import struct
import zlib
from pathlib import Path

SCRIPT = """// Public deterministic GMAG compatibility fixture; no thermal noise.
SetGridSize(32, 16, 1)
SetCellSize(5e-9, 5e-9, 5e-9)
Msat = 800e3
Aex = 13e-12
alpha = 0.1
EnableDemag = false
SetGeom(ImageShape("geometry/mask.png"))
m.LoadFile("initial.ovf")
B_ext = Vector(0, 0, 0.02)
OutputFormat = OVF2_TEXT
TableSave()
SaveAs(geom, "geometry")
SaveAs(m, "initial")
Run(1e-10)
TableSave()
SaveAs(m, "final")
"""
def png():
    def chunk(tag, data):
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data))
    raw = b"".join(b"\0" + b"\0" * 16 + b"\xff" * 16 for _ in range(16))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 32, 16, 8, 0, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))

def ovf():
    header = """# OOMMF OVF 2.0
# Segment count: 1
# Begin: Segment
# Begin: Header
# Title: Synthetic uniform magnetization
# meshtype: rectangular
# meshunit: m
# xmin: 0
# ymin: 0
# zmin: 0
# xmax: 1.6e-7
# ymax: 8e-8
# zmax: 5e-9
# xbase: 2.5e-9
# ybase: 2.5e-9
# zbase: 2.5e-9
# xnodes: 32
# ynodes: 16
# znodes: 1
# xstepsize: 5e-9
# ystepsize: 5e-9
# zstepsize: 5e-9
# valuedim: 3
# valuelabels: mx my mz
# valueunits: 1 1 1
# End: Header
# Begin: Data Text
"""
    return (header + "1 0 0\n" * 512 + "# End: Data Text\n# End: Segment\n").encode("ascii")

def prepare(dest):
    dest.mkdir(parents=False, exist_ok=False)
    (dest / "geometry").mkdir()
    files = {"run.mx3": SCRIPT.encode("ascii"), "initial.ovf": ovf(),
             "geometry/mask.png": png(),
             "run.mx3.inputs.json": b'{"Files":["initial.ovf","geometry/mask.png"]}\n'}
    for name, data in files.items():
        (dest / name).write_bytes(data)
    return {name: {"bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()}
            for name, data in sorted(files.items())}

if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("destination", type=Path)
    args = p.parse_args()
    print(json.dumps(prepare(args.destination), indent=2, sort_keys=True))
