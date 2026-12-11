# M3 — Isolated GPU admission core

Date: 2026-12-11. Scope: first implementation slice of M3, not an integrated GPU controller. Integration base: 8027dff61ab2dbe84b63367faaa93e6a0658fd9a. Upstream baseline: 6e5c98bb66735e09d35f28145f337755c0893e79.

## Implementation and decisions

The new package is cmd/mumax3-server/internal/gpucontrol. Its only dependencies are the Go standard library. The original compute.go, RPC, queue, file service and simulator remain unchanged. No production code imports the package yet.

- Identity and ordinal are supplied by a separately verified inventory; blank identifiers, negative ordinals and duplicate UUIDs/ordinals are rejected. The package does not discover or verify physical UUIDs. All supplied devices begin disabled.
- A mutex serializes permission changes and local claim admission. Status snapshots are independent, deterministic copies. One token authorizes one attempt against one peer. No external I/O is performed under the lock.
- ResolveClaim distinguishes a confirmed empty reply or proven pre-send failure, a granted ID, and an ambiguous outcome. A granted job ID remains recorded if disable arrives before the response; a subsequent Start records actual launch. Finish records process exit; Complete requires externally verified finalization. Neither method checks those external facts.
- Disable and DrainAll close local admission without cancelling in-flight claims or accepted jobs. DrainAll is atomic in memory only. MarkUncertain retains ownership, and enabling a device does not clear uncertainty. No reconciliation method is provided until the required evidence is defined.
- Tokens are checked against the current operation and rejected if stale. Their monotonic sequence does not wrap, but uniqueness is only within one manager lifetime; persistent operation generations are not yet implemented.
- Eligible and Drained describe logical local state only. They are not sufficient production admission or handover checks: durability, verified identity, process/RPC observations and physical availability must be added before integration. BeginClaim is a local linearization point, not yet an atomic handoff to an actual network transport. Do not equate its successful return with an RPC having been sent or accepted. One local grant per GPU does not establish distributed exactly-once execution.

## Validation

Local isolated environment: Linux amd64, Go 1.23.2. Direct Git access from the test environment failed (GitHub DNS resolution unavailable). The upstream module declaration was reconstructed from the fetched go.mod; its Git blob hash matched b6c4a35bf0422da134bfc67ce7acaf1b1ac80a65. Only the new package was materialized and tested; this was not a full repository checkout, server build or end-to-end test. No CUDA or laboratory nodes were used.

Commands executed from the isolated module root:
- gofmt -w cmd/mumax3-server/internal/gpucontrol/*.go
- go test -count=1 -v ./cmd/mumax3-server/internal/gpucontrol — PASS, six top-level tests including three subtests of disable-during-claim, 0.004 s.
- go test -race -count=20 ./cmd/mumax3-server/internal/gpucontrol — PASS, 1.044 s; no race reported in the tested scenarios.
- go vet ./cmd/mumax3-server/internal/gpucontrol — exit 0.
The combined command returned EXIT:0. Published blobs were fetched back and matched local tested hashes:
- manager.go: 3eb4d9c8c5a7d776bb23850c9d7051044b59f190
- manager_test.go: e9d34bd525862fd71cad270a0c3e082d5f1e51bd

Test coverage: invalid inventory and disabled defaults; independent snapshots; normal claim/start/finish/complete; rejection of invalid transitions and stale tokens; disable before a simulated response (empty, granted, ambiguous); atomic in-memory drain of both devices and uncertain publication; 32 concurrent requests with exactly one admitted per device; sequence exhaustion. These are unit-level state transitions, not actual RPC exchanges or simulator execution. Race detector success is not a proof of absence of all races.

## Remaining work and acceptance gate

Before production integration: define durable desired state and journal, fail-closed persistence behavior, explicit initialization/recovery and non-reused generations across restart. Define UUID/ordinal correlation and inventory changes. Review transport handoff, legacy GiveJob timeout and reconciliation, including process launch/publication errors; verify actual queue and process states. Develop mock-mumax and isolated RPC integration tests. Add API/UI only after these invariants and recovery are implemented. Windows execution and all physical tests on the laboratory nodes remain deferred. No server deployment or configuration changes.

Reversal: this slice is an isolated package not used by the server; leaving its topic branch unmerged (or reverting its additions after review) leaves upstream behavior unchanged. No runtime files or research data are modified.
