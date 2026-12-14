# Minimal GPU visibility extension
Scope narrowed 2026-12-14: original queue, RPC, process runner, publication,
watchdog and numerical engine remain unchanged. No alternate worker.
Explicit -gpu-uuids lists physical devices, probes each with CUDA visibility
restricted and starts all listed slots disabled. The original process
constructor masks each child to one UUID and uses CUDA ordinal zero.
Without this flag the original GPU discovery and execution environment remain.
Permission checks occur before each original GiveJob call; a request already
started may finish and an accepted job runs normally. Busy covers the original
lifecycle through UpdateJob. Legacy RPC errors retain original behavior; idle
is local activity only, not verified remote publication or physical release.


## Local control
GET /gpu-control/status returns configured UUIDs, enabled and busy flags.
POST /gpu-control/permission with JSON {"uuid":"GPU-...","enabled":true}
changes one permission. Mutations require a loopback client and loopback Host;
browser Origin must match if supplied. No token in UI. The original status page
shows the controls; use localhost or a loopback IP to change permissions.
Remote users may monitor but cannot change GPU permissions. Existing RPC and
simulation controls are untouched. This is a minimal native API, not a claim
of compatibility with the previous GPUadmin managed contract. The adapter
must explicitly be reviewed before deployment. State is in memory; explicit
UUID mode starts disabled on every restart. No physical release certificate.
