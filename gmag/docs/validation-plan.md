# Validation plan — GMAG MuMax-server

Status: planned criteria, not new results. Development tests without CUDA or production services.

## M0–M6
M0: original Linux/Windows builds from the same commit. M1: HTTP/RPC, minimal real Linux simulation, Windows execution. M2: interoperability of original/modified nodes on an isolated network. M3: individual GPU control. M4: draining and reconciliation. M5: persistence/API/UI. M6: full physical validation and authorized deployment. Physical M1 Windows and M2 tests are deferred by the operator; M3/M4 design and unit tests can proceed without treating earlier gates as passed.

## Unit tests (without simulator)
- Blocked initialization, duplicate/missing identifiers or ambiguous mapping, idempotent enable/disable, no token when permission is false.
- Normal claim and completion, two independent resources, rejection of late/duplicate tokens, no double grant.
- Deterministic barriers rather than sleeps for disable before, during and after a claim. Disable while RPC returns empty, an ID or an ambiguous timeout; no further call when drained; granted IDs are completed; uncertainty is not released. Enable during draining.
- Process failure, pending finalization, publication failure, coordinator outage, persistence failure, restart recovery with uncertain operations. Do not equate context cancellation with absence of a grant.
- Drain all, zero enabled GPUs, unknown new GPU, ordinal reordering, corrupt configuration. Verify that locks are not held during I/O. Run go test and go test -race when the environment permits.

## External mock-mumax simulator (Go)
Independent executable under gmag/tests/mock-mumax; configurable via file/environment, no CUDA required. Implement only necessary CLI behavior: -test -v, -test -gpu=N, execution with -gpu, -http, -cache, -f=0 and input URL. Fixture-defined virtual GPUs, controllable logs and duration, stdout/stderr output, configurable exit code, synthetic results clearly marked as such. Provide start/end barriers and controlled failure; avoid sleeps as the primary synchronization mechanism. Reuse httpfs where appropriate, without modifying production packages to accommodate the mock. Do not portray mocked results as CUDA validation or scientific output.
Integration tests in temporary directories and an isolated network with no routes to production. The original server listens on all available interfaces despite -l; changing the port alone is insufficient. Simulate an originating server and compute node, response delay/loss after grant, HTTP error, active job, queue availability with zero GPUs. Assert claim count, execution count, results, absence of duplicates within the tested scope, and final state. Use injectable time control where possible.
API tests: missing/incorrect credentials, valid POST, non-mutating GET, stale generation, persistence and status reads. Do not expose test APIs to the LAN.

## Evidence and delivery criteria
Record exact commit, Go/OS, commands, results and limitations; do not publish secrets or local data. Build only ./cmd/mumax3-server and the mock with CGO_ENABLED=0 for Linux/Windows; run relevant server and auxiliary package tests, without requiring CUDA for the entire upstream repository. Do not deliver modified executables as validated without actual compilation and software tests. Pending physical tests with the operator: Windows -h, isolated startup, real simulation, interoperability, physical UUID, draining under load and restart. No tests on active nodes without an explicitly authorized window.
