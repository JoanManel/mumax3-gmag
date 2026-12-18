# v0.2.0 — MuMax Server and MuMax Admin

Independent extension of MuMax3. Based on upstream master commit
`6d9d4a07bee7ca8501697b28af8a8e9e6014478f` (8 December 2026).
All upstream benchmark, documentation and build-script changes are retained.
The official numerical engine is not modified or bundled.

## Changes since v0.1.0-rc2

- Independent MuMax Admin discovery and dashboard; explicit opt-in mutual TLS
  remote GPU authority, while standalone and local managed modes remain.
- Persistent distributed job reservations and conservative handling of uncertain
  jobs; no speculative reassignment without terminal evidence.
- Operator Kill records terminal cancellation and preserves partial results.
  Redo explicitly deletes previous output and redispatches a job.
- Improved queue telemetry, compact status page, rounded display of GPU-seconds
  without changing accounting, and neutral dashboard title.

## Packages
Separate Windows and Linux AMD64 archives for each executable, plus SHA-256
checksums and a commit manifest. Install the official MuMax3 simulator and
compatible NVIDIA driver separately. Use the included service deployment and
queue safety documentation. The binary names remain unchanged.

Drain existing workers and check origin queues before updating every server.
Keep the existing mode, credentials and service configuration; back up the
previous binaries. Do not mix old and new queue implementations and assume
the same recovery guarantees.

## Validation and limitations
The publication workflow requires software tests, Linux race tests, builds and
package installation/uninstallation smoke tests on Windows and Linux.
These are not physical GPU execution or independent security certification.
The legacy distributed RPC and file service are not encrypted; use a trusted
private compute network. GPU permissions start disabled in explicit UUID mode.
No automatic fallback or global GPU allocation. See SECURITY.md and
docs/queue-safety.md for deployment and recovery limitations.
