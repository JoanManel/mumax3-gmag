#!/usr/bin/env python3
"""Collect license evidence for the actual MuMax-server Go dependency graph.

Run from repository root with the verified module cache. Output must be a new
directory. This is an inventory, not an automatic legal determination.
"""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess


def json_stream(data):
    decoder = json.JSONDecoder()
    pos = 0
    while pos < len(data):
        while pos < len(data) and data[pos].isspace():
            pos += 1
        if pos == len(data):
            return
        obj, pos = decoder.raw_decode(data, pos)
        yield obj


def legal_name(name):
    upper = name.upper()
    return any(upper == base or upper.startswith(base + ".")
               for base in ("LICENSE", "LICENCE", "COPYING", "NOTICE", "PATENTS", "COPYRIGHT"))


def collect(output):
    output.mkdir(parents=True, exist_ok=False)
    raw = subprocess.check_output(
        ["go", "list", "-mod=readonly", "-deps", "-json", "./cmd/mumax3-server"],
        text=True, encoding="utf-8"
    )
    groups = {}
    for pkg in json_stream(raw):
        module = pkg.get("Module")
        if not module:
            continue
        name = module["Path"] + "@" + module.get("Version", "source")
        root = Path(module["Dir"]).resolve(strict=True)
        directory = Path(pkg["Dir"]).resolve(strict=True)
        directory.relative_to(root)
        group = groups.setdefault(name, {"root": root, "dirs": {root}})
        if group["root"] != root:
            raise RuntimeError("inconsistent module root")
        while directory != root:
            group["dirs"].add(directory)
            directory = directory.parent
    goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()).resolve(strict=True)
    groups["Go standard library/toolchain"] = {"root": goroot, "dirs": {goroot}}
    manifest = []
    for index, (name, group) in enumerate(sorted(groups.items()), 1):
        files = []
        root = group["root"]
        for directory in sorted(group["dirs"]):
            for file in sorted(directory.iterdir()):
                if legal_name(file.name) and file.is_file() and not file.is_symlink():
                    rel = file.relative_to(root)
                    dest = output / f"{index:02d}" / rel
                    dest.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copyfile(file, dest)
                    data = dest.read_bytes()
                    digest = hashlib.sha256(data).hexdigest()
                    lines = [x.strip() for x in data.decode("utf-8", "replace").splitlines() if x.strip()][:4]
                    files.append({"path": rel.as_posix(), "sha256": digest, "bundle": dest.relative_to(output).as_posix()})
                    print(name, rel.as_posix(), digest, " | ".join(lines))
        if not files:
            raise RuntimeError("no license evidence found for " + name)
        manifest.append({"module": name, "files": files})
    (output / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print("License inventory modules:", len(manifest))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    collect(args.output)


if __name__ == "__main__":
    main()
