# MuMax Admin — phase 1 (read-only)

An independent, experimental monitor for MuMax3 GMAG RC2 or compatible servers.
No changes to the compute server or GPUAdmin are needed. No GPU or CUDA is
required on the monitor machine.

Build from the repository root:

```sh
CGO_ENABLED=0 go build -trimpath -o mumax3-admin ./cmd/mumax3-admin
go test ./cmd/mumax3-admin
```

On Windows use PowerShell and name the output `mumax3-admin.exe`.

Run with an explicit authorized IPv4 scan scope:

```sh
./mumax3-admin -scan=192.0.2.1-20 -ports=35360
```

Replace the example documentation network with your own addresses.
Open http://127.0.0.1:35362/. The dashboard host defaults to loopback;
use an SSH tunnel to view it remotely, or explicitly bind to a trusted
interface with `-l`. There is no dashboard authentication or TLS yet:
do not expose it to untrusted networks. Only scan networks you administer.
The input supports comma-separated IPv4 ranges and inclusive port ranges
(up to 32 ports and 2048 unique targets).

Discovery uses the MuMax server scan syntax but probes only GET
`/gpu-control/status` and GET `/queue/status`. It never uses the upstream
Ping RPC (which would register the monitor as a compute peer), never
follows redirects, and does not send authorization credentials. It does
not discover unmodified upstream servers without these APIs. Configure
one canonical address per server; aliases are not deduplicated.
Display names are resolved using the monitor host’s system resolver (local
hosts file or DNS, depending on OS configuration). Unresolved nodes display
their address alone; names are never used as request destinations.
The monitor scans periodically (default 60 seconds) and polls discovered
nodes (default 5 seconds). Requests are bounded by a timeout and a
32-worker pool. Full scans may delay subsequent refreshes. The browser
refreshes every 5 seconds. The inventory is in memory only.

A node is online when both APIs return valid data, partial when only one
does, and unavailable when neither does. Previously discovered
unavailable nodes remain listed until restart. Missing telemetry is
excluded from totals, never interpreted as an empty queue or a free GPU.
Coverage is shown separately. Queue counts refer to jobs owned by each
node, regardless of where execution takes place. GPU busy describes the
MuMax lifecycle only, not GPU utilization by other software.
An empty GPU array means no UUID telemetry, not necessarily no hardware.

## Future remote administration

Phase 2 will require explicit authenticated remote authority, encrypted
transport and an exclusive ownership configuration. Keep the existing
managed loopback contract unchanged by default. Remote disable must
prevent new admissions, preserve existing jobs, and report drained only
after completion and result publication. No automatic fallback or
reassignment on loss of communication. Phase 1 has no mutation endpoints.
