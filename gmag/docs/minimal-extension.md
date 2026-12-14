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
No API or UI mutation exposed at this checkpoint, so explicit controlled
startup is deny-only until the next integration. No GPUadmin conformance claim.
