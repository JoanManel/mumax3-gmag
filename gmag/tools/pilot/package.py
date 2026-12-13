#!/usr/bin/env python3
"""Package a native CI-tested server and public pilot tools; never sign a release."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys

def main():
    binary=Path(sys.argv[1]).resolve(strict=True)
    dest=Path(sys.argv[2])
    dest.mkdir(parents=True,exist_ok=False)
    name="mumax3-server.exe" if os.name=="nt" else "mumax3-server"
    shutil.copy2(binary,dest/name)
    for source,target in [
        ("gmag/tools/pilot/pilot.py","pilot.py"),
        ("gmag/docs/physical-pilot.md","PILOT.md"),
        ("gmag/docs/scientific-compatibility.md","SCIENTIFIC.md"),
        ("gmag/tests/scientific-compatibility/prepare.py","scientific/prepare.py"),
        ("gmag/tests/scientific-compatibility/compare.py","scientific/compare.py"),
        ("LICENSE","LICENSE")]:
        p=dest/target
        p.parent.mkdir(parents=True,exist_ok=True)
        shutil.copyfile(source,p)
    subprocess.run([sys.executable,"gmag/tools/license_inventory.py","--output",str(dest/"notices")],check=True)
    commit=subprocess.check_output(["git","rev-parse","HEAD"],text=True).strip()
    (dest/"COMMIT").write_text(commit+"\n",encoding="ascii")
    (dest/"BUILD").write_text(subprocess.check_output(["go","version"],text=True)+"CGO_ENABLED=0\n",encoding="ascii")
    lines=[]
    for p in sorted(dest.rglob("*")):
        if p.is_file():
            with p.open("rb") as f:
                lines.append(hashlib.file_digest(f,"sha256").hexdigest()+"  "+p.relative_to(dest).as_posix())
    (dest/"SHA256SUMS").write_text("\n".join(lines)+"\n",encoding="utf-8")

if __name__=="__main__":
    main()
