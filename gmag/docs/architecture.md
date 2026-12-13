# Architecture — GMAG MuMax-server

Status: initial proposal, 2026-12-11; project boundary clarified 2026-12-13. See project-status.md for implementation evidence. Upstream baseline: 6e5c98bb66735e09d35f28145f337755c0893e79. Objective: manual control and eventual external coordination of GPU resources without replacing the simulation engine or distributed scheduler.

## Boundaries
- Upstream MuMax3: numerical simulation and CUDA; retain the existing executable and its CLI.
- MuMax-server: queue, file service, peers, fair-share, watchdog and processes. The compute service is independent of GPU availability.
- Local GPU manager (new, Go): inventory, admission authorization, activity, uncertainty, persistence and transitions. It is the authority for local server job claims, not a physical reservation against unrelated applications.
- API and web interface (new): status queries and authenticated change requests, using the same contract. An external coordinator is optional and not required for operation.
- External resource administration (GPUadmin): independent project with a master and a host-local GPU agent. The master decides desired allocations and priorities; only the host-local agent consumes the native MuMax control interface through an adapter. Neither replaces the distributed MuMax scheduler. Do not introduce OCR or other client dependencies into this fork.

## Reviewed upstream code
`compute.go`: DetectGPUs probes ordinals using -test; RunComputeService places indices in an idle channel, takes a GPU before WaitForJob, and returns it to the channel in defer. WaitForJob periodically calls FindJob; FindJob invokes remote GiveJob. NewProcess creates the directory and stdout through httpfs and invokes the external simulator. Process.Run writes liveness, results and fair-share information. UpdateJob refreshes the queue.
`que.go`/`user.go`: GiveJob marks the job in the originating node's memory before returning its identifier. `rpc.go`: GET RPC, client timeout of 2 s, no authentication in the reviewed implementation. `watchdog.go`: can requeue jobs without heartbeats based on disk and memory state; it is not an exactly-once assignment protocol. `main.go`: listeners also bind other interfaces; do not rely on -l to isolate a test. `status.go`: existing interface, without GPU controls.
Do not reuse Kill for draining (it terminates the process). Do not alter fair-share policy or result structure without a justified need and tests.

## Proposed changes
1. Go manager with a small internal API, explicit synchronization and CUDA-independent tests. One authoritative path for claim admission; no lock held during RPC or external process execution.
2. GPU identity: verified association between physical UUID and effective CUDA ordinal; do not derive UUIDs from nvidia-smi ordering. External discovery through NVML/nvidia-smi is possible, but correlation with the actual ordinal requires design and validation. Do not authorize unknown, ambiguous or hidden devices. Respect CUDA_VISIBLE_DEVICES.
3. Adapt the compute loop with bounded claims, one grant per GPU by default, and admission checks before each GiveJob RPC. Avoid unnecessary concurrent claims. If an RPC began before draining, retain responsibility until reconciliation.
4. Add durable desired state and uncertain operations, conservative recovery, then API and UI. Separate administrative control from legacy distributed RPC; authenticated changes, POST, loopback binding by default, external credentials, no secrets in the repository.
5. Preserve legacy protocol compatibility where safe. Do not promise exactly-once semantics with legacy peers: investigate a negotiated claim extension with idempotency, identification and reconciliation before automatic handovers under uncertainty.

## Initially out of scope
Power and temperature control, multiple simulations per GPU, concurrent inference, forced termination, global orchestration, CUDA changes, or wholesale RPC/watchdog replacement without justification. Physical monitoring and safety controls are independent. A GPU idle from the server's perspective is not necessarily physically free.

## External integration boundary (2026-12-13)
The fork owns admission by physical GPU UUID, manual and external permission, accepted work, publication, logical drain, durable receipts and explicit recovery. GPUadmin owns host-wide physical inventory and verification, resource reservations, transitions between unrelated applications and global policy. A logical drain is necessary but not sufficient evidence for physical release. Ordinary standalone operation remains available when managed mode is not explicitly configured. In managed mode both manual and external permissions must permit a new claim; removing either does not terminate accepted work. Queue, peer and file services remain independent of GPU admission.

The G0.3 v1 shared protocol remains the compatibility baseline. A future general local-agent/client boundary is under review in GPUadmin; no new wire format, credential delegation, enrollment or migration is approved by this clarification. Do not duplicate the external adapter or scheduler in the fork. See [local control conformance](local-control-conformance.md) for the implemented managed grant runtime, explicit standalone/managed modes and the normative v1.0–v1.2 references. Earlier deny-only development evidence remains in [external permission](external-permission.md).

## Current candidate and remaining work
The protected origin and controlled worker are separate roles of the same executable. Standalone workers have native manual allocation controls; managed workers accept allocation commands exclusively through the enrolled host-local GPUadmin interface, with native safety eligibility bound to enrollment. Neither mode changes automatically on disconnect. See [server configuration](server-configuration.md), [development roadmap](development-roadmap.md), [recovery roadmap](recovery-roadmap.md) and [UI requirements](ui-requirements.md). Physical release and deployment remain separate gates.
