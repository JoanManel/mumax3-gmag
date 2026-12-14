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
Select -gpu-mode standalone (default) or -gpu-mode managed at startup.
Managed requires explicit -gpu-uuids and a private GMAG_GPU_CONTROL_TOKEN
environment variable (at least 32 characters, no whitespace).
GET /gpu-control/status returns UUID, enabled and busy flags in either mode.
Standalone: POST /gpu-control/manual, local browser controls shown.
Managed: POST /gpu-control/permission, local agent only, Authorization:
Bearer <token>; browser Origin rejected. Manual route rejects all requests,
even stale pages. Both mutation routes accept JSON {"uuid":"GPU-...","enabled":true}
and require loopback source and Host. No token in the page.
Remote clients can monitor. No automatic mode change on disconnect.
Existing simulation controls, RPC, queue and publication are untouched.
This minimal API is not the previous GPUadmin managed contract; coordinate
adapter changes before deployment. State remains in memory and explicit UUID
mode starts disabled on restart. No physical release certificate.
