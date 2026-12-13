# Isolated physical acceptance plan

Status: proposed test protocol, not an execution log. For the 2026-12-14 reversible pilot, follow [physical-pilot.md](physical-pilot.md). Obtain operator authorization for an idle GPU and a separate test root before any hardware probe or service change. Use trusted simulation inputs and a trusted simulator; process containment is a lifecycle boundary, not a sandbox for hostile scripts. Do not modify existing queues, power settings, inference services, firewall rules or production units.

## Preparation

Build from an exact reviewed commit using Go 1.26.12. On Linux set CGO_ENABLED=0 in the build environment; on Windows PowerShell set $env:CGO_ENABLED="0". From the source repository run go mod verify, go build -mod=readonly -o <private-test-binary> ./cmd/mumax3-server and the applicable tests. Record commit, toolchain, binary SHA-256, GPU UUID and actual engine version. Generate the notice inventory and retain build evidence. Do not install over a legacy executable.

Use separate local private state/spool/work directories, a disposable input root, and distinct ports. Verify underlying mounts and free space. On Linux provision and verify a cgroup v2 parent delegated to the actual test account; no root execution as a workaround for production delegation. Windows requires a working native Job Object in the intended account/context. Do not create another authority for a GPU already under a worker or legacy scheduler. Verify physical idle status and operator control independently.

## Origin

From the disposable job root, create a user subdirectory and two independent self-contained .mx3 jobs without existing .out. External private credential JSON has keys Admin and Workers (map worker ID to credential); use distinct randomly generated 32-byte lowercase hex secrets, not repository examples. Store state, credentials and certificate/key outside the root, with appropriate OS access control. Use a private CA and leaf certificate with the exact literal IP SAN. Keep private keys out of Git and logs.

First start the isolated origin executable with -listen-only -l <IP:PORT> -protected-origin <absolute-db> -protected-origin-credentials <absolute-json> -protected-origin-init -protected-origin-cert <absolute-cert> -protected-origin-key <absolute-key>. Initialization creates the protected root binding and starts the server. Subsequent starts omit -protected-origin-init. Read the OriginID from the protected root marker or authenticated status; never replace the marker or DB to recover. Loopback-only HTTP is permitted for an explicit local fixture; require TLS for network tests. Configure -protected-origin-io-timeout for the test transfer environment. Validate certificate, origin identity and access policy before worker initialization.

## Worker

Private JSON uses these actual fields:
- Mode: explicit standalone or managed for fresh initialization. See local-control-conformance.md.
- Database, NvidiaSMI, Executable, WorkDir, SpoolDir: absolute paths; Cache optional absolute path.
- CgroupRoot: verified delegated Linux cgroup v2 parent (Windows uses native Job Objects).
- Listen: explicit literal loopback IP and nonzero port; AdminToken: independently generated 32-byte lowercase hex secret.
- UUIDs: exact selected GPU UUID list in configured slot order.
- Origins: array of objects Address, OriginID, Worker, Credential, CAFile (absolute explicit trusted CA path for TLS).
- ProbeTimeout, RequestTimeout, optional BulkTimeout, HeartbeatInterval, PollInterval: positive Go duration strings; poll at least 1s. Choose operational values based on the test and retain them in evidence.

With the authorized GPU idle, run <private-test-binary> -worker-config <absolute-json> -worker-init exactly once. This probes CUDA, creates a new disabled DB and exits. Ordinary start: <private-test-binary> -worker-config <absolute-json>. It checks inventory without invoking a simulator probe. Verify all admissions disabled and no new simulator. Never initialize over an existing DB; inventory mismatch or recovery-required is a stop condition.

Open the configured exact local HTTP address in the browser, enter the admin token locally. Confirm status, permission, drain and stale-revision behavior. Do not expose the control port to LAN. Remote control requires an explicitly authorized tunnel or local agent; never bypass the Host/Origin checks.

## Acceptance sequence

1. Read-only inventory and idle verification; initialize and start the isolated worker. Confirm disabled admission and no child process. Confirm browser connection and no stored token.
2. Run one small self-contained real MuMax script (e.g. 16x16x1), compare numerical output to a separately authorized direct run of the same engine/script. Check actual logs, bibliography, table and requested OVF outputs, metadata, manifest, receipt and exit code. No mock result counts as CUDA validation.
3. With a second queued test job, disable while the first is running. Confirm the first completes normally without kill, output verified/published, process tree quiescent, durable Drained true and the second input unclaimed. Verify GPU context and physical state independently. If any evidence is uncertain, stop rather than clear state.
4. Repeat on Windows in the intended account, and then one cross-OS authenticated TLS origin/worker test using actual private network and certificates. Check correct UUID, certificate/identity rejection and normal result transfer. Network access changes need prior approval.
5. Clean stop after drain; verify restart preserves disabled intent and origin completed reservations. Record actual service-manager stop/signal behavior before proposing systemd/Windows service installation. No forced stop, restart test or simulated crash on an active production workload.
6. Only after these pass, plan a separate operator-approved real OCR/MuMax handover. Drained proves owned operation quiescence, not exclusive external GPU availability. Confirm external processes, model residency, VRAM and every device in a grouped reservation independently.

Retain command outputs, DBs, logs, receipts, version/hash evidence and originals. Do not delete the protected root marker, overwrite the DB, requeue uncertain jobs or remove staging to force recovery. Stop only the isolated test processes after verified drain. Existing production remains untouched. Full origin queue dashboard, auxiliary input manifest and operator reconciliation policy are separate decisions before production. There is no automatic production migration.
