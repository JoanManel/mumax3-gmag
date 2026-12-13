"""Native isolated helper smoke test; no CUDA or production actions."""
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time

SCRIPT = Path(__file__).with_name("pilot.py").resolve()

def port():
    with socket.socket() as s:
        s.bind(("127.0.0.1",0))
        return s.getsockname()[1]

def main(server, mock):
    server, mock = str(Path(server).resolve(strict=True)), str(Path(mock).resolve(strict=True))
    with tempfile.TemporaryDirectory() as tmp:
        parent=Path(tmp)
        origin,worker=parent/"origin",parent/"worker"
        addr=f"127.0.0.1:{port()}"
        def call(*args,ok=True):
            r=subprocess.run([sys.executable,str(SCRIPT),*map(str,args)],
                             capture_output=True,text=True,timeout=30)
            if (r.returncode==0)!=ok:
                raise RuntimeError("unexpected helper result: "+r.stdout+" "+r.stderr)
            return r.stdout
        call("origin","--root",origin,"--engine",mock,"--worker","fixture","--listen",addr)
        call("origin","--root",origin,"--engine",mock,"--worker","fixture","--listen",addr,ok=False)
        proc=subprocess.Popen([server,"-server-config",str(origin/"origin.json"),"-protected-origin-init"],
                              stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        try:
            until=time.monotonic()+15
            while True:
                result=subprocess.run([sys.executable,str(SCRIPT),"status","--root",str(origin),"--role","origin"],
                                      capture_output=True,text=True,timeout=20)
                if result.returncode==0:
                    assert json.loads(result.stdout)["Total"]==0
                    break
                if proc.poll() is not None or time.monotonic()>until:
                    raise RuntimeError("isolated origin not ready")
                time.sleep(.2)
            call("invite","--root",origin,"--worker","fixture")
            call("invite","--root",origin,"--worker","fixture",ok=False)
            params=["worker","--root",worker,"--engine",mock,"--smi",mock,
                    "--gpu","GPU-11111111-1111-1111-1111-111111111111",
                    "--listen",f"127.0.0.1:{port()}","--invite",origin/"invites/fixture.json"]
            if os.name!="nt":
                params.extend(["--cgroup",os.environ["GMAG_PILOT_TEST_CGROUP"]])
            call(*params)
            cfg=json.loads((worker/"worker.json").read_text())
            assert cfg["Mode"]=="standalone" and cfg["UUIDs"]==["GPU-11111111-1111-1111-1111-111111111111"]
            assert not Path(cfg["Database"]).exists()
            if os.name=="nt":
                subprocess.run([server,"-worker-config",str(worker/"worker.json"),"-worker-preflight"],check=True,timeout=30)
                assert not Path(cfg["Database"]).exists()
            call("submit","--root",origin,"--name","smoke","--steps",10)
            call("submit","--root",origin,"--name","smoke","--steps",10,ok=False)
            assert json.loads(call("status","--root",origin,"--role","origin"))["Counts"]=={"queued_candidate":1}
        finally:
            # This disposable fixture has no running worker or grants.
            proc.terminate()
            proc.wait(timeout=10)
    print("Native pilot helper: fresh private roots, origin invitation, disabled worker configuration, submission and no overwrite passed.")

if __name__=="__main__":
    main(*sys.argv[1:])
