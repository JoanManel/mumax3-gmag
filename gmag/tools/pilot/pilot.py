#!/usr/bin/env python3
"""Prepare isolated MuMax-server pilot configuration. No service changes, GPU
probes, permission changes, or automatic initialization/start/stop."""
import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import ssl
import subprocess
import sys
import urllib.request

UUID = re.compile(r"GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\Z")
NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}\Z")
HEX32 = re.compile(r"[0-9a-f]{32}\Z")
HEX64 = re.compile(r"[0-9a-f]{64}\Z")

def read_json(p):
    return json.loads(Path(p).read_text(encoding="utf-8-sig"))

def write_json(p, value):
    with open(p, "x", encoding="utf-8", newline="\n") as f:
        json.dump(value, f, indent=2)
        f.write("\n")
    if os.name != "nt":
        os.chmod(p, 0o600)

def new_private_root(p):
    p = Path(p).absolute()
    p.mkdir(mode=0o700, parents=False, exist_ok=False)
    if os.name == "nt":
        # Restrict the newly created empty tree before writing any secrets.
        # The parent must already be a trusted, private location.
        system32 = Path(os.environ["SystemRoot"]) / "System32"
        import csv
        raw = subprocess.check_output([str(system32/"whoami.exe"), "/user", "/fo", "csv", "/nh"], text=True)
        sid = next(csv.reader(raw.splitlines()))[1]
        if not re.fullmatch(r"S-1-[0-9-]+", sid):
            raise ValueError("could not identify current account SID")
        subprocess.run([str(system32/"icacls.exe"), str(p), "/inheritance:r",
                        "/grant:r", "*"+sid+":(OI)(CI)F"], check=True,
                       stdout=subprocess.DEVNULL)
    else:
        p.chmod(0o700)
    return p.resolve(strict=True)

def executable(value):
    p = shutil.which(value) or value
    p = Path(p).resolve(strict=True)
    if not p.is_file():
        raise ValueError("executable is not a regular file")
    return str(p)

def address(value, loopback=False):
    # IPv4 only in this pilot helper; runtime supports additional literal IPs.
    host, sep, port = value.rpartition(":")
    if not sep or not port.isdecimal() or not 1 <= int(port) <= 65535:
        raise ValueError("literal IPv4:port required")
    ip = ipaddress.IPv4Address(host)
    if ip.is_unspecified or (loopback and not ip.is_loopback):
        raise ValueError("invalid listener address")
    if value != f"{ip}:{int(port)}":
        raise ValueError("noncanonical address")
    return ip

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

def request(addr, route, token, body=None, ca=None):
    scheme = "https" if ca else "http"
    address(addr, loopback=not ca)
    handlers = [urllib.request.ProxyHandler({}), NoRedirect()]
    if ca:
        ctx = ssl.create_default_context(cadata=ca)
        ctx.minimum_version = ssl.TLSVersion.TLSv1_3
        handlers.append(urllib.request.HTTPSHandler(context=ctx))
    opener = urllib.request.build_opener(*handlers)
    raw = None if body is None else json.dumps(body).encode()
    q = urllib.request.Request(f"{scheme}://{addr}{route}", data=raw,
                               headers={"Authorization":"Bearer "+token,
                                        "Content-Type":"application/json"})
    with opener.open(q, timeout=15) as response:
        b = response.read(2*1024*1024+1)
        if len(b)>2*1024*1024:
            raise ValueError("oversized status response")
        return json.loads(b)

def origin(args):
    ip = address(args.listen)
    if len(set(args.worker)) != len(args.worker) or not all(NAME.fullmatch(w) for w in args.worker):
        raise ValueError("distinct portable worker IDs required")
    tls = bool(args.cert or args.key or args.ca)
    if tls and not all((args.cert,args.key,args.ca)):
        raise ValueError("cert, key and CA must be supplied together")
    if not ip.is_loopback and not tls:
        raise ValueError("network origin requires TLS")
    engine = executable(args.engine)
    root = new_private_root(args.root)
    for name in ("jobs", "state", "private", "cache", "invites"):
        (root/name).mkdir()
    config = dict(Role="protected-origin", JobsRoot=str(root/"jobs"), Executable=engine,
                  Cache=str(root/"cache"), Listen=args.listen, ListenOnly=True,
                  Scan=str(ip), Ports=args.listen.split(":")[1],
                  Database=str(root/"state/origin.sqlite3"),
                  Credentials=str(root/"private/credentials.json"),
                  IOTimeout="30s", BulkTimeout="30m")
    if args.trusted_dashboard_clients:
        config["TrustedDashboardClients"]=args.trusted_dashboard_clients
    if tls:
        for source,name in [(args.cert,"server.pem"),(args.key,"server.key"),(args.ca,"ca.pem")]:
            shutil.copyfile(Path(source).resolve(strict=True), root/"private"/name)
            if os.name!="nt":
                (root/"private"/name).chmod(0o600)
        config.update(Certificate=str(root/"private/server.pem"),Key=str(root/"private/server.key"))
    write_json(root/"private/credentials.json",
               dict(Admin=secrets.token_hex(32), Workers={w:secrets.token_hex(32) for w in args.worker}))
    write_json(root/"origin.json",config)
    write_json(root/"pilot.json", {"Role":"origin","Version":1})
    print(f"Prepared {root/'origin.json'} (no server started). Initialize once with -protected-origin-init.")

def checked_root(p,role):
    root=Path(p).resolve(strict=True)
    if read_json(root/"pilot.json")!={"Role":role,"Version":1}:
        raise ValueError("not a prepared pilot root")
    return root

def invite(args):
    root=checked_root(args.root,"origin")
    config=read_json(root/"origin.json")
    creds=read_json(config["Credentials"])
    token=creds["Workers"][args.worker]
    marker=read_json(root/"jobs/.gmag-origin.json")
    oid=marker["OriginID"]
    if not HEX32.fullmatch(oid) or Path(marker["Database"]).resolve()!=Path(config["Database"]).resolve():
        raise ValueError("origin marker identity mismatch")
    ca=(root/"private/ca.pem").read_text(encoding="ascii") if "Certificate" in config else ""
    status=request(config["Listen"],"/gmag/v1/status",token,{},ca)
    if status.get("OriginID")!=oid:
        raise ValueError("origin status identity mismatch")
    dest=root/"invites"/(args.worker+".json")
    write_json(dest,dict(Address=config["Listen"],OriginID=oid,Worker=args.worker,Credential=token,CAPEM=ca))
    print(f"Private invitation: {dest}. Transfer securely to this worker only; contains a credential.")

def worker(args):
    if not args.gpu or len(set(args.gpu))!=len(args.gpu) or not all(UUID.fullmatch(x) for x in args.gpu):
        raise ValueError("explicit distinct full GPU UUIDs required")
    address(args.listen,loopback=True)
    engine=executable(args.engine)
    smi=executable(args.smi)
    if os.name=="nt":
        if args.cgroup:
            raise ValueError("Windows uses native Job Objects; omit --cgroup")
        cg=""
    else:
        if not args.cgroup:
            raise ValueError("Linux requires an independently delegated cgroup v2 parent")
        p=Path(args.cgroup).resolve(strict=True)
        if not p.is_dir() or not (p/"cgroup.controllers").is_file() or not (p/"cgroup.events").is_file():
            raise ValueError("not a cgroup v2 directory")
        cg=str(p)
    invites=[read_json(p) for p in args.invite]
    seen=set()
    for i in invites:
        if set(i)!={"Address","OriginID","Worker","Credential","CAPEM"} or not HEX32.fullmatch(i["OriginID"]) or not HEX64.fullmatch(i["Credential"]) or not NAME.fullmatch(i["Worker"]):
            raise ValueError("invalid invitation")
        if i["OriginID"] in seen:
            raise ValueError("duplicate origin")
        seen.add(i["OriginID"])
        reply=request(i["Address"],"/gmag/v1/status",i["Credential"],{},i["CAPEM"])
        if reply.get("OriginID")!=i["OriginID"]:
            raise ValueError("origin identity mismatch")
    enrolled=None
    if args.mode=="managed":
        if not args.enrollment:
            raise ValueError("managed mode requires the agreed private GPUadmin enrollment JSON")
        enrolled=read_json(args.enrollment)
        if set(enrolled)!={"Coordination","Environment"} or not isinstance(enrolled["Environment"],list):
            raise ValueError("expected Coordination and Environment")
        options=enrolled["Coordination"]
        address(options["Listen"],loopback=True)
        if options["Listen"]==args.listen:
            raise ValueError("separate coordination port required")
        if not isinstance(options.get("NativeEnabledUUIDs"),list) or not set(options["NativeEnabledUUIDs"]).issubset(args.gpu):
            raise ValueError("explicit native eligibility required")
        for field in ("Marker","CredentialFile"):
            if not Path(options[field]).is_absolute():
                raise ValueError("absolute enrollment paths required")
        if Path(options["Marker"]).exists() or not Path(options["Marker"]).parent.is_dir():
            raise ValueError("fresh independent witness path required")
        if not HEX64.fullmatch(Path(options["CredentialFile"]).read_text(encoding="ascii").strip()):
            raise ValueError("invalid coordination credential file")
    elif args.enrollment:
        raise ValueError("standalone rejects enrollment")
    root=new_private_root(args.root)
    for name in ("state","work","spool","cache","private"):
        (root/name).mkdir()
    origins=[]
    for n,inv in enumerate(invites):
        cfg={k:inv[k] for k in ("Address","OriginID","Worker","Credential")}
        if inv["CAPEM"]:
            ca=root/"private"/f"origin-{n}.pem"
            ca.write_text(inv["CAPEM"],encoding="ascii")
            cfg["CAFile"]=str(ca)
        origins.append(cfg)
    config=dict(Mode=args.mode, Database=str(root/"state/worker.sqlite3"), NvidiaSMI=smi,
                Executable=engine, WorkDir=str(root/"work"), SpoolDir=str(root/"spool"),
                Cache=str(root/"cache"), CgroupRoot=cg, Listen=args.listen,
                AdminToken=secrets.token_hex(32), UUIDs=args.gpu, Origins=origins,
                ProbeTimeout="60s", RequestTimeout="30s", BulkTimeout="30m",
                HeartbeatInterval="2s", PollInterval="2s")
    if args.trusted_local_browser:
        config["TrustedLocalBrowser"]=True
    if args.simulation_gui:
        config["SimulationGUI"]=True
    if enrolled:
        config.update(enrolled)
    write_json(root/"worker.json",config)
    write_json(root/"pilot.json",{"Role":"worker","Version":1})
    print(f"Prepared {root/'worker.json'} (no GPU probe or permission change). Initialize once only in the authorized idle window.")

def submit(args):
    root=checked_root(args.root,"origin")
    if not NAME.fullmatch(args.name) or not 1<=args.steps<=1000000:
        raise ValueError("portable new job name and 1..1000000 steps required")
    user=root/"jobs"/"pilot"
    user.mkdir(exist_ok=True)
    if user.is_symlink() or not user.is_dir():
        raise ValueError("invalid pilot directory")
    folder=user/args.name
    folder.mkdir(exist_ok=False)
    script=f"""// GMAG physical pilot: public field-only example, no research data.
SetGridSize(64, 64, 1)
SetCellSize(5e-9, 5e-9, 5e-9)
Msat = 800e3
Aex = 13e-12
alpha = 0.1
EnableDemag = false
m = Uniform(1, 0, 0)
B_ext = Vector(0, 0, 0.02)
FixDt = 1e-13
OutputFormat = OVF2_TEXT
TableSave()
SaveAs(m, "initial")
Run({args.steps} * 1e-13)
TableSave()
SaveAs(m, "final")
"""
    tmp=folder/".run-pending"
    tmp.write_bytes(script.encode("ascii"))
    tmp.rename(folder/"run.mx3")
    print(f"Submitted isolated fixture: {folder/'run.mx3'}; fixed steps={args.steps}")

def status(args):
    root=checked_root(args.root,args.role)
    if args.role=="worker":
        cfg=read_json(root/"worker.json")
        data=request(cfg["Listen"],"/control/v1/status",cfg["AdminToken"])
    else:
        cfg=read_json(root/"origin.json")
        creds=read_json(cfg["Credentials"])
        ca=(root/"private/ca.pem").read_text(encoding="ascii") if "Certificate" in cfg else ""
        data=request(cfg["Listen"],"/gmag/v1/dashboard-history",creds["Admin"],{"After":"","Limit":100},ca)
    print(json.dumps(data,indent=2))

def verify(args):
    root=Path(args.root).resolve(strict=True)
    for line in (root/"SHA256SUMS").read_text(encoding="utf-8").splitlines():
        digest,sep,name=line.partition("  ")
        p=(root/name).resolve(strict=True)
        p.relative_to(root)
        if not sep or not HEX64.fullmatch(digest) or not p.is_file():
            raise ValueError("invalid checksum manifest")
        with p.open("rb") as f:
            if hashlib.file_digest(f,"sha256").hexdigest()!=digest:
                raise ValueError(f"checksum mismatch: {name}")
    print("Bundle SHA-256 manifest verified; compare COMMIT with the approved candidate.")

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    sub=parser.add_subparsers(dest="command",required=True)
    def cmd(name,func):
        p=sub.add_parser(name);p.set_defaults(func=func);p.add_argument("--root",required=True,type=Path);return p
    p=cmd("origin",origin);p.add_argument("--engine",required=True);p.add_argument("--listen",default="127.0.0.1:35460")
    p.add_argument("--worker",action="append",required=True);p.add_argument("--cert");p.add_argument("--key");p.add_argument("--ca");p.add_argument("--trusted-dashboard-clients")
    p=cmd("invite",invite);p.add_argument("--worker",required=True)
    p=cmd("worker",worker);p.add_argument("--engine",required=True);p.add_argument("--smi",default="nvidia-smi")
    p.add_argument("--listen",default="127.0.0.1:35461");p.add_argument("--gpu",action="append",required=True)
    p.add_argument("--invite",action="append",required=True);p.add_argument("--cgroup")
    p.add_argument("--mode",choices=("standalone","managed"),default="standalone");p.add_argument("--enrollment");p.add_argument("--trusted-local-browser",action="store_true");p.add_argument("--simulation-gui",action="store_true")
    p=cmd("submit",submit);p.add_argument("--name",required=True);p.add_argument("--steps",type=int,default=10)
    p=cmd("status",status);p.add_argument("--role",choices=("origin","worker"),required=True)
    cmd("verify",verify)
    args=parser.parse_args()
    args.func(args)

if __name__=="__main__":
    try:
        main()
    except (OSError,ValueError,KeyError,subprocess.SubprocessError) as e:
        # Never dump configuration or credentials in an exception traceback.
        sys.exit("Pilot operation refused: "+type(e).__name__+". Check the private configuration and requested paths.")
