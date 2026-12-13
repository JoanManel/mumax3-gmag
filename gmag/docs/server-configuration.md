# External server configuration

The same MuMax-server executable supports the historical server, protected origin, and controlled-worker roles. Allocation mode (standalone/managed) is a property of the controlled worker; it is not the origin role. A managed or standalone worker consumes jobs from explicit protected origins and does not need a local copy of the user's input tree. This change is independent of GPUadmin and does not change the wire contract.

## Origin startup

The default remains the process working directory, with the original command-line options. An explicit absolute existing directory can be selected with `-jobs-root`:

```powershell
& "C:/MuMax/Server/mumax3-server.exe" -jobs-root "D:/MuMax/Simulations" -exec "C:/MuMax/Engine/mumax3.exe"
```

On Linux the same option accepts an absolute Unix path. With an explicit root use an absolute simulator path (or a PATH command) and an absolute cache path if set. The root must exist and must not be a volume root. Resolve aliases and select the working directory once, before acquiring the persistent root lock, opening the queue, or starting listeners. The native queue, HTTP paths, protected marker/lock and result publication continue to use the same root. Job IDs retain relative user/job paths. No files are moved or copied. Do not change the root of an active installation; quiesce and reconcile first, and preserve the ledger and marker together. This does not implement root migration.

An alternative is `-server-config /absolute/path/server.json`. The file must be outside JobsRoot and at most 64 KiB. Specify the exact Role and JobsRoot fields. Other command-line options cannot be combined with this file, except the explicit maintenance flag `-protected-origin-init`. Invalid or conflicting configuration fails startup rather than silently reverting to defaults or legacy mode. Example for the historical server (trusted isolated networks only; its legacy HTTP API is not a security sandbox):

```json
{
  "Role": "legacy",
  "JobsRoot": "D:/MuMax/Simulations",
  "Executable": "C:/MuMax/Engine/mumax3.exe",
  "Cache": "D:/MuMax/Cache",
  "Listen": "127.0.0.1:35360",
  "ListenOnly": true,
  "Scan": "127.0.0.1",
  "Ports": "35360",
  "Timeout": "2s",
  "HalfLife": "24h",
  "Log": true
}
```

For protected origin, use Role "protected-origin", JobsRoot, Database (absolute origin ledger path outside JobsRoot), Credentials (absolute private credential file outside JobsRoot), Listen (explicit IP/port), ListenOnly true. Optional Certificate and Key must be supplied together, outside the root; TLS is required outside loopback. IOTimeout sets the positive protected HTTP I/O deadline. Existing defaults apply when optional keys are omitted. Initialization remains a separate explicit maintenance invocation; it is not persisted in JSON. No credential values belong in this configuration or in Git. Existing protection rules remain in effect. The historical server must not be exposed to untrusted clients; selecting a root is not filesystem sandboxing.

## Controlled workers

Use the existing absolute `-worker-config` JSON path. Mode remains explicitly standalone or managed. Executable, NvidiaSMI, WorkDir, SpoolDir, Database, Cache and Origins remain independent. Do not supply JobsRoot or origin configuration flags to a controlled worker: the origin owns the simulation tree. See [local control conformance](local-control-conformance.md). An origin and worker may run as separate processes of the same executable with independent configurations.

## Acceptance

Unit tests cover strict JSON, path and role validation. Hosted tests start an actual legacy server from an unrelated directory via flags and JSON, verify queue identity, HTTP reads and root lock. The protected TLS hosted regression starts its actual origin from a different directory with external JSON and explicit JobsRoot and checks protected worker publication and drain. Negative process tests reject invalid, empty, conflicting and in-tree configuration before queue locking. Native Linux and Windows CI is required. No CUDA, production credentials or operational state is used. Physical GPU acceptance and service installation remain separate.
