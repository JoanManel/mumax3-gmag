# Minimal upstream extension — experimental checkpoint

Baseline: 6e5c98bb66735e09d35f28145f337755c0893e79. Existing candidate retained at 702c9339c3ce399c26146424b9862ea90387da14.
This checkpoint ports the in-memory admission manager and adds a legacy
GiveJob admission adapter with synthetic tests. It is intentionally not wired
into production startup yet: verified UUID binding, persistent uncertainty
and publication evidence are prerequisites. Original runtime is unchanged.
Every peer request needs its own admission token; a veto prevents the next
request, not completion of an already accepted job. Legacy RPC errors are
ambiguous and block retry and drain. No exactly-once claim is made.
No API or wire contract change; not an operational GPUadmin candidate.
Next: connect the adapter to compute.go while retaining NewProcess and
Process.Run, after establishing trustworthy completion and error handling.

## Admission transport checkpoint
A separate single-request HTTP transport rejects redirects, bounds response size,
and avoids connection reuse. Responses must identify a .mx3 job on the responding
peer. Malformed replies are uncertain, never empty grants. This is intentionally
conservative and requires compatibility testing against actual upstream job IDs.
The adapter remains disconnected from startup; no durable recovery or verified
publication exists in this branch yet. CI runs isolated admission tests on Linux
and Windows, plus Linux race checks; no executable artifact is produced.

## Compute integration checkpoint
RunComputeService retains its original path by default. An internal, non-startup
controlled path uses per-slot loops, the existing peer registry, NewProcess,
Process.Run, Processes and UpdateJob. It does not implement a second process
runner or origin scheduler. A grant remains owned after veto; preparation,
execution notification or publication verification failures retain uncertainty.
A missing verifier is a hard failure, not a drain certificate. The slot is a
placeholder for a verified CUDA ordinal; do not activate until verified UUID
binding and durable uncertainty handling are implemented. The original process
runner ignores some I/O errors; the next checkpoint must address this before
any live controlled use. No CLI, API or deployment change.
