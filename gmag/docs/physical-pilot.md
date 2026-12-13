# Physical pilot — 2026-12-14

Candidate only. No production deployment or branch merge. Use the same tested
MuMax-server binary on Windows and Linux; retain the currently installed real
MuMax3 CUDA engine (not the mock). The pilot has separate origin and worker
processes. Standalone means independent manual allocation, not legacy peer
discovery. Protected distributed scheduling uses explicitly configured origins,
not automatic LAN discovery. Do not mix official peers with a protected root.
The original queue and all research files stay untouched.

## 0. Candidate acquisition

Download the native Windows/Linux pilot artifact from the successful Actions
run on gmag/physical-pilot, matching its COMMIT file. Unzip into a new private
directory. Python 3.11+ is required for the helper. Run
`python pilot.py verify --root .` and compare COMMIT against the approved
checkpoint. SHA256SUMS is integrity evidence, not a signed release. Keep
the original engine and DLLs/library paths; check its version and hash.
Linux may need chmod u+x mumax3-server after extracting.

Reproducible source alternative: checkout the exact candidate commit in a fresh
clone; use Go 1.26.12, GOTOOLCHAIN=local, CGO_ENABLED=0, go mod download,
go mod verify, go test -mod=readonly -count=1 -timeout=120s ./cmd/mumax3-server/...,
go build -mod=readonly -o <new absolute path> ./cmd/mumax3-server.
Run Python gmag/tools/pilot/package.py <binary> <new directory> for the
same bundle layout; do not install over an existing executable. Retain the
license inventory. Windows PowerShell sets $env:CGO_ENABLED='0' and
$env:GOTOOLCHAIN='local'; Bash uses export.

## 1. Before touching the official installation

Operator must explicitly authorize the window on each machine. Record the
official server path, working directory, exact arguments, account, launch
mechanism (service/task/console/systemd), startup policy and current job root.
Save its executable/configuration hashes and a backup of the existing
configuration; never modify, rename, delete, or copy over the production root.
Check the official UI of all affected origins for pending/running simulations
and the actual child processes. If any pending or accepted jobs exist, do not
stop that server until the operator resolves them normally. Prevent new
submissions/peer admissions during the window. Stop the OCR service through
its existing documented process, verify GPU clients are actually idle. Do not
stop processes merely because their names match; do not kill accepted jobs.

Windows read-only inspection (PowerShell):
```powershell
Get-CimInstance Win32_Process | Where-Object Name -like 'mumax*' | Select-Object ProcessId,ParentProcessId,ExecutablePath,CommandLine
Get-CimInstance Win32_Service | Where-Object PathName -match 'mumax' | Select-Object Name,State,StartMode,StartName,PathName
Get-ScheduledTask | Where-Object {$_.Actions.Execute -match 'mumax'} | Select-Object TaskName,TaskPath,State
nvidia-smi --query-gpu=index,name,uuid,memory.used,memory.total --format=csv
nvidia-smi --query-compute-apps=pid,gpu_uuid,used_memory --format=csv
```

Inspect console/shortcut working directory and task actions separately.
For an actual Windows service, after quiescence use Stop-Service -Name
<verified exact name>; for an actual scheduled task, prevent its specific
restart trigger (record original state) and stop it through its normal
mechanism only when idle; for a console, Ctrl+C in that console after idle.
Do not use Stop-Process -Force, taskkill, or close a live compute console.
Confirm no server/simulator PID from the official instance and no competing
GPU clients; Windows WDDM process/VRAM data may be incomplete.

Linux read-only inspection:
```sh
ps -eo pid,ppid,user,args | grep '[m]umax'
systemctl list-units --type=service --all | grep -i mumax || true
systemctl --user list-units --type=service --all | grep -i mumax || true
nvidia-smi --query-gpu=index,name,uuid,memory.used,memory.total --format=csv
nvidia-smi --query-compute-apps=pid,gpu_uuid,used_memory --format=csv
```

For the verified PID, read /proc/PID/exe, /proc/PID/cwd and
/proc/PID/cmdline. For a verified unit, record systemctl cat/show including
restart policy; stop that exact unit (system or user as appropriate) only
after idle. For console use Ctrl+C only after idle. Do not disable or remove
units automatically. Ensure no restart automation can unexpectedly reintroduce
another scheduler while pilot GPUs are enabled.

## 2. ANA first: local standalone

The following example is run from the extracted bundle, under the intended
Windows user account in a private local parent. Choose actual existing engine
path and explicitly select UUID(s) from nvidia-smi; do not use ordinal numbers.
Use new private roots (must not exist). If a step fails, retain evidence and
stop; do not reuse partially initialized directories.

```powershell
$Kit = (Get-Location).Path
$Server = Join-Path $Kit 'mumax3-server.exe'
$Engine = Read-Host 'Absolute path to the installed real mumax3.exe'
$Origin = Join-Path $HOME 'gmag-pilot-origin-20261214'
$Worker = Join-Path $HOME 'gmag-pilot-standalone-20261214'
$GPU = Read-Host 'Full GPU UUID from nvidia-smi'
python "$Kit/pilot.py" origin --root "$Origin" --engine "$Engine" --worker ana
& $Server -server-config "$Origin/origin.json" -protected-origin-init
```

Keep the origin console open. In a second PowerShell, set the same variables
($Kit, $Server, $Engine, $Origin, $Worker, $GPU). Prepare the worker:
```powershell
python "$Kit/pilot.py" invite --root "$Origin" --worker ana
python "$Kit/pilot.py" worker --root "$Worker" --engine "$Engine" --gpu "$GPU" --invite "$Origin/invites/ana.json"
& $Server -worker-config "$Worker/worker.json" -worker-preflight
if ($LASTEXITCODE -ne 0) { throw "Containment preflight failed; stop" }
& $Server -worker-config "$Worker/worker.json" -worker-init
if ($LASTEXITCODE -ne 0) { throw "Worker initialization failed; stop" }
& $Server -worker-config "$Worker/worker.json"
```

If nvidia-smi is not on PATH, pass --smi <absolute path>. Repeat --gpu for
each independently authorized selected GPU. Initialization runs a real CUDA
probe per selected UUID; do this only after the verified idle check. All
standalone permissions start disabled. No managed enrollment needed.

Open http://127.0.0.1:35461/ and enter AdminToken from worker.json locally.
Open http://127.0.0.1:35460/dashboard and enter Admin from
origin/private/credentials.json locally. Never paste secrets into chat or
logs. The helper generates unique random secrets and restricts fresh private
roots to the current account (Windows icacls, Linux 0700). Verify ACLs on the
actual account and keep all files in trusted private storage.
No credentials in URLs. Use a third PowerShell with $Kit/$Origin/$Worker:
```powershell
python "$Kit/pilot.py" status --root "$Worker" --role worker
python "$Kit/pilot.py" submit --root "$Origin" --name 01-smoke --steps 10
```

Enable one GPU in Compute service. Verify real CUDA engine exit 0, final
published jobs/pilot/01-smoke/run.out, stdout.txt, table.txt, initial/final OVF,
.gmag-inputs.json and .gmag-publication.json on disk. Check physical GPU
activity using nvidia-smi and compare the smoke results with a separate direct
engine run under identical GPU mask, after drain. Do not run competing
baselines during a worker's authorization.

Disable all and verify logical drain. Queue two more jobs while disabled:
```powershell
python "$Kit/pilot.py" submit --root "$Origin" --name 02-drain --steps 100000
python "$Kit/pilot.py" submit --root "$Origin" --name 03-next --steps 10
```

Enable only the selected GPU. As soon as 02 is Running, disable that GPU
via UI; verify the accepted job completes and publishes, then LocalDrained
true, no 03 grant and no owned simulator process. 100000 fixed steps is a
provisional long test, not a guaranteed wall-clock duration. If it finishes
before withdrawal, repeat using fresh names and a suitable step count (up to
1e6), never delete/requeue the earlier result. Do not enable another GPU if
testing single-GPU admission exclusion. Re-enable, confirm 03 completes,
then disable all again. For multiple GPUs test independent withdrawal with
separate work and check UUID/process mapping.

For scientific auxiliary-file tests use scientific/prepare.py to create a
fresh directory under origin/jobs/pilot while all GPU admissions are disabled.
The fixture is a candidate until real CUDA validates it. Copy identical inputs
for direct and distributed runs, compare via scientific/compare.py. Record
engine hash, driver, GPU UUID, table/OVF values and complete publication
evidence. No bitwise floating point equality requirement.

## 3. Shutdown and rollback (all modes)

Standalone: use Disable all GPUs, wait until each device reports Healthy,
LocalDrained, idle, no token/uncertainty; independently verify the contained
process tree and GPU clients. Managed: ask GPUadmin for deny for every
affected profile and verify the external logical drain plus physical evidence.
Do not attempt manual managed allocation. If any result is uncertain, block
handover and preserve evidence; do not clear a database, witness, staging
directory or marker. Once drained, Ctrl+C in the worker's own foreground
console and wait for normal exit; on Linux a directed SIGTERM to the exact
worker PID is also supported. Do not send a group interrupt while a simulator
is running. Standalone clean shutdown durably disables admissions; managed
clean shutdown preserves external permission, so deny first. No automated
service-manager hard timeout. Stop the origin only when all workers using it
are drained and stopped and history has no active, sealed, installing or
uncertain grants. Origin foreground Ctrl+C after that gate; its current
runtime has no explicit graceful HTTP shutdown handler. Restart origin
without -protected-origin-init and worker without -worker-init. Test clean
restart while denied; verify state and results retained, no fresh admission.

To restore official installation: verify all pilot workers stopped, no
contained/stray simulator or competing GPU client, and all managed reservations
reconciled. Keep pilot roots and evidence private, unchanged. Restore exact
original launch account, arguments, working directory, service/task restart
policy, and verify original executable/config hashes. Start the verified
original unit (Start-Service / systemctl start / original console/task);
verify original queue/history and expected compute configuration, then restore
OCR only under its normal GPU allocation policy. Never point official server
at the protected pilot root. No in-place data migration is needed. A failing
drain or unknown physical process is a rollback blocker, not a reason to kill.

## 4. Linux worker and three-host protected distributed test

Use the same native Linux server bundle and real installed engine. First
verify cgroup v2 and the intended account has an actual delegated subtree
that can create a child cgroup and launch using clone3 CLONE_INTO_CGROUP.
Do not substitute sudo/root execution for a deployment boundary. A candidate
interactive systemd user scope procedure (verify on this host; not a tested
production systemd unit):
```sh
systemd-run --user --scope --unit=gmag-pilot --property=Delegate=yes bash
CG="/sys/fs/cgroup$(awk -F: '$1=="0"{print $3}' /proc/self/cgroup)"
test -f "$CG/cgroup.controllers" && test -w "$CG/cgroup.procs" || exit 1
mkdir "$CG/pilot-processes" || exit 1
printf '%s\n' "$$" > "$CG/pilot-processes/cgroup.procs" || exit 1
# Keep the scope shell alive across clean worker restarts; use "$CG" as --cgroup.
```

Check cgroup ownership/delegation, no unrelated processes, and record the
exact path. If delegation, clone3 or containment fails, stop; Linux is not
accepted and do not weaken containment. Run -worker-config <absolute JSON> -worker-preflight before initialization on every host; it starts only the trusted bootstrap with a closed gate and verifies native attachment and empty-tree cleanup without any GPU/engine or database activity. It is not a physical GPU test.

For a three-host pilot choose one reachable origin (e.g. on Linux), distinct
test port 35460 and explicit private IP. Use a NEW origin root, not the ANA
loopback root; keep the prior ANA pilot evidence. TLS required outside
loopback. Generate a dedicated short-lived private test CA and server leaf
with exact IP SAN (OpenSSL on the chosen host, private working directory):
```sh
umask 077
IP='<actual authorized origin IPv4>'
openssl req -x509 -newkey rsa:3072 -nodes -days 3 -subj '/CN=GMAG pilot CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' -keyout ca.key -out ca.pem
openssl req -new -newkey rsa:2048 -nodes -subj '/CN=GMAG pilot origin' -keyout server.key -out server.csr
printf 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=IP:%s\n' "$IP" > server.ext
openssl x509 -req -in server.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 3 -extfile server.ext -out server.pem
```

Run from Linux bundle (set KIT, ENGINE, ORIGIN to actual absolute paths):
```sh
python3 "$KIT/pilot.py" origin --root "$ORIGIN" --engine "$ENGINE" --listen "$IP:35460" --worker ana --worker max --worker nvidioso --cert server.pem --key server.key --ca ca.pem
"$KIT/mumax3-server" -server-config "$ORIGIN/origin.json" -protected-origin-init
```

From another shell create one invitation per worker with pilot.py invite.
Transfer each JSON securely to its assigned host's private storage; it contains
only that worker credential and the public CA, not the CA/server private key
or administrator token. Do not send to chat/Git. Do not install the CA globally.
Network/firewall access only on the approved origin port and approved clients;
test route and TLS trust, no certificate bypass. Browser dashboard with
private CA may require trusted local browser configuration; do not ignore TLS
errors. Use local status helper if browser trust is not provisioned.

On each host create a new worker root using the assigned invitation, actual
engine and selected UUID(s); Linux adds --cgroup "$CG". Windows uses the same
procedure as ANA with new root and copied invitation. Each admin listener is
loopback 35461 on its own host. Start workers disabled, verify all identities.
Enable individually and submit enough unique pilot jobs; observe each assigned
worker, accepted tokens, output publication, independence and orderly drain.
Optionally configure multiple origins by repeating --invite for each explicitly
allowed origin. No automatic protected discovery exists; legacy discovery
cannot be used for safe managed handover. Test disconnect with idle, denied
workers first; any in-flight ambiguous outcome retains its reservation. Do not
stage crash tests on real accepted work during the first physical window.

## 5. Managed (conditional, after bilateral readiness)

Use a fresh worker root and independent DB/witness; never convert standalone
DB. Stop/drain standalone first. Retain the same protected origin if all
previous grants are completed and the new managed worker ID/credential is
already provisioned; otherwise create a new isolated origin and invitation.
GPUadmin local agent must be ready with exact host ID, authority ID/lineage,
recipient ID, independent per-GPU profiles, scope and credential. No unilateral
mapping or permission commands from this helper.

Create private enrollment JSON containing exactly Coordination and Environment.
Example shape, with placeholders replaced by values agreed independently at
both ends (one GPU; repeat nonoverlapping singleton profiles, sort Access by
ProfileID):
```json
{
  "Coordination": {
    "Marker": "<absolute independent witness directory>/continuity.json",
    "Listen": "127.0.0.1:35462",
    "CredentialFile": "<absolute private coordination token file>",
    "AuthorityID": "<GPUadmin authority>",
    "AuthorityLineage": "<canonical authority lineage UUID>",
    "RecipientID": "<agreed recipient>",
    "HostID": "<agreed host ID>",
    "Profiles": [["gmag-gpu-mapping/1", "<recipient>", "Profile-A", "1", [["<host>", "<GPU UUID>"]], [["Scope-A", [["<host>", "<GPU UUID>"]]]]]],
    "Access": [{"ProfileID":"Profile-A","Grant":true,"Deny":true}],
    "NativeEnabledUUIDs": ["<GPU UUID>"],
    "MaxBodyBytes": 8192,
    "MaxIdentifierBytes": 128
  },
  "Environment": ["SystemRoot=C:\\Windows", "PATH=<verified stable executable and DLL paths>"]
}
```

Environment is explicit and stable; include actual required engine/CUDA/DLL
paths and SystemRoot on Windows, Linux library paths as required; no inherited
volatile session data. Do not set a restrictive numeric CUDA_VISIBLE_DEVICES.
The coordination credential is a distinct 32-byte lowercase hex secret in a
private file; restrict its directory and file to the intended service account
per the runtime's Windows/Linux checks, independently of other tokens. Witness
parent must exist outside worker DB parent; retain independently. Use
pilot.py worker --mode managed --enrollment <private enrollment JSON> with
the normal engine, UUID, invite and cgroup arguments; then run the containment preflight, initialize once,
start and query the local coordination endpoint through GPUadmin. Bootstrap
recipient lineage using the approved independent enrollment procedure, never
accept arbitrary identity substitution. Verify external deny, native eligibility,
manual UI controls absent and authenticated manual mutation rejected. Grant
and deny through the real local adapter only, retain receipts and revisions.
If adapter not ready, defer managed tests. No new recovery authority; dirty
managed continuity blocks startup until joint reconciliation.

## 6. Evidence and limits

Record exact commit/hash of server and engine, OS/CUDA/driver, selected UUID,
original service inventory, test case, observed states, command exit and
publication paths. Keep private logs/spool/DB/witness, origin receipts and
input manifests, not in public Git. Separate actual hardware results from
synthetic CI. No automatic installation as permanent systemd or Windows
service in this window; use foreground execution to minimize rollback
complexity. Service manager integration, persistent delegation, multi-user
authorization, automatic peer discovery for protected workers and migration
of real queues remain later work. No physical GPU release based on a timeout.
