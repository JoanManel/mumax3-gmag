# Architecture — GMAG MuMax-server

Status: initial proposal, 2026-12-11. Upstream baseline: 6e5c98bb66735e09d35f28145f337755c0893e79. Objective: manual control and eventual external coordination of GPU resources without replacing the simulation engine or distributed scheduler.

## Boundaries
- Upstream MuMax3: numerical simulation and CUDA; retain the existing executable and its CLI.
- MuMax-server: queue, file service, peers, fair-share, watchdog and processes. The compute service is independent of GPU availability.
- Local GPU manager (new, Go): inventory, admission authorization, activity, uncertainty, persistence and transitions. It is the authority for local server job claims, not a physical reservation against unrelated applications.
- API and web interface (new): status queries and authenticated change requests, using the same contract. An external coordinator is optional and not required for operation.
- General GMAG coordinator: separate project, proposed in Python. Do not duplicate OCR or MuMax schedulers. Do not introduce OCR dependencies into this fork.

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
