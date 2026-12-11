# Project status and continuity — GMAG MuMax-server

2026-12-11. Public fork of mumax/3, exact baseline 6e5c98bb66735e09d35f28145f337755c0893e79. Integration branch gmag-server, upstream master unchanged; contracts on docs/gmag-gpu-control-contract. No changes to the original simulator or server in this batch. Private operational information and equipment details remain outside this fork.

## Evidence supplied by the operator before the fork
- M0: Go 1.26.8 linux/amd64, CGO_ENABLED=0, successful Linux static x86-64 ELF and Windows x86-64 PE32+ builds from the baseline commit. Linux executable -h succeeded from local disk after correcting copied-file permissions. Windows execution not yet performed.
- M1.1: rebuilt upstream server, successful HTTP and RPC WhatsTheTime in an isolated network namespace with no visible GPUs.
- M1.2: minimal real CUDA simulation with rebuilt server, one visible physical GPU, 16x16x1 mesh; exitstatus 0, table.txt and OVF generated, fair-share updated, queue FINISHED. Minor anomaly in the loopback GUI address log, without impact on results, still pending. No distributed multi-node test or modified-server validation.
- M1.3 Windows deferred by explicit operator instruction, as are all new tests on laboratory computers while production simulations are running. Do not stop any node, including the originating queue node. No deployment.

## Decisions and plan
Go; retain upstream simulator and reuse protocol/scheduler when compatible; independent future external general coordinator. Proposed UUID-based GPU manager with separate permission/activity/certainty, draining, persistence, authenticated API and mock-mumax. See [architecture](architecture.md), [GPU control contract](gpu-control-contract.md) and [validation plan](validation-plan.md). No new implementation or tests executed.
M0 completed; M1 Linux validated, Windows pending; M2 interoperability pending; M3/M4/M5 design, implementation and tests pending; M6 deployment pending. Isolated software design and tests may proceed without replacing physical validation.
Next step: review contracts, define internal Go interface and CUDA-independent manager tests; determine UUID/ordinal correlation and uncertain claim semantics before integrating the loop. Mock and unit tests before changing the scheduler. Do not merge into gmag-server without review/authorization. Do not run tests on laboratory computers now.

## Language policy
Public repository documentation, source code, comments, filenames, identifiers, UI text, commit messages, pull requests and issues use English. Private working conversations and internal laboratory documentation may remain in Catalan. The initial Catalan documentation was translated and renamed before integration; technical scope, baseline and validation status are unchanged. See [AGENTS.md](../../AGENTS.md).

## M3 admission core — 2026-12-11

Initial contracts were merged through PR #1, commit 8027dff61ab2dbe84b63367faaa93e6a0658fd9a. The documentation branch was retained. The next topic branch is gmag/m3-gpu-control-core (the upstream dev branch prevents using dev/ as a branch namespace). The new independent Go package cmd/mumax3-server/internal/gpucontrol implements an in-memory admission state machine and unit tests; the original scheduler is unchanged. Code and tests at commit 135410309e89f092afb7b9b0a9eddea608b7a8b7. See [M3 admission core](m3-admission-core.md) for precise scope, hashes and test evidence.

Local Go 1.23.2 Linux amd64: six tests including three claim-response subtests passed; race detector with count=20 passed, go vet passed. Published blobs match tested files. The environment could not clone GitHub; isolated new package and verified go.mod only, not a full server build. No physical or distributed RPC validation and no deployment.

M3 partially implemented and unit-tested, not complete. M4 draining semantics partially covered in memory; durable state, identity discovery, transport handoff, actual process/publication observations and reconciliation remain pending. Next step: durable journal and generation/recovery design, then mock and RPC adapter tests before scheduler integration. M1 Windows and all new tests on laboratory computers remain deferred. No change to M2, M5 or M6 acceptance gates.

## M3 durable admission prototype — 2026-12-11

Code and tests at 727444267e6fdf044d22f6adb7e06c137e1044dd, still in PR #2. The new DurableManager reuses the in-memory transitions and commits them to a checksummed append-only Linux journal before acknowledging success. Exclusive persistent lock, explicit initialization, retained sequence within one intact lineage, recovery of unfinished operations as uncertain, and global local admission block on persistence failure. Exact inventory match required. Non-Linux runtime deliberately unsupported; Windows test executable cross-compiled but not run. See [durable admission](m3-durable-admission.md) for precise implementation, hashes, tests and limitations.

Local isolated Go 1.23.2 Linux module: 12 top-level tests passed (six new), 20 repeated runs with race detector passed, go vet passed, Windows test executable cross-compilation passed. Published blobs match tested hashes. No server compilation, physical or RPC validation, abrupt-death/power-loss test, independent sync-failure test or deployment. Clean reopen tests must not be described as real crash recovery. Abandoned locks require investigation; no automatic recovery/reset. Journal grows without compaction and cannot detect complete suffix rollback by itself.

M3 partially implemented, M4 local semantics partially validated, M5 persistence prototype Linux only. Next step: persistence/recovery contract review, Windows backend, lineage/retention, fault and crash tests, then mock and RPC adapter before compute-loop integration. M1 Windows and all new tests on laboratory nodes remain deferred. No change to M2 or M6 gates. PR #2 remains open; no merge authorization for this new code yet.

## Persistence decision — 2026-12-11

The operator agrees to use SQLite instead of further expanding the custom Linux journal. See [persistence decision](persistence-decision.md). Preferred Go driver modernc.org/sqlite (CGO-free); exact dependency version and toolchain compatibility pending. Retain the tested admission state machine and historical journal evidence, replace the prototype persistence layer rather than maintain two stores. One local database per server, no shared network database or central dependency. No SQLite implementation or tests yet. Next step: pin compatible dependencies, define transactional schema, controller ownership and recovery, implement and validate the replacement before scheduler integration. M3/M4 remain partial; M5 has historical Linux prototype only; all laboratory tests remain deferred. PR #2 stays open.

## SQLite schema and driver feasibility — 2026-12-11

See [SQLite feasibility](sqlite-feasibility.md). Candidate modernc.org/sqlite v1.64.0 requires Go 1.26.0; local Go 1.23.2 and unavailable module proxy block a local Go driver build. No go.mod change. Proposed STRICT SQLite schema and Python-only schema tests published at 3978c168ab4c99bd0b80ac0bfba271a3f0379875: 7/7 actual SQLite 3.46.1 tests passed, published blobs verified. Separate hosted CI probe branch gmag/ci-sqlite-probe at 9a479762d384f207a36b01dd2c13816c9db87800, run 48874322269 (Linux/Windows, Go 1.26.8, CGO disabled), started; inspect final outcomes before accepting driver. M3/M4 partial; M5 schema tested, Go SQLite adapter pending. Custom Linux journal prototype still present but superseded as the production direction. Next: verify CI, dependency and toolchain decision, implement SQLite replacement plus lifetime ownership and recovery tests. No scheduler integration or laboratory tests. PR #2 remains open.

### CI feasibility result
Run 48874322269 completed successfully on hosted Linux and Windows. Logs confirm Go 1.26.8 amd64, CGO disabled, modernc.org/sqlite v1.64.0 / libc v1.80.1, go mod verify passed and SQLite 3.54.1 smoke probe passed on both platforms. This unblocks development using isolated hosted CI, not a validated Go persistence adapter. Proposed Go 1.26 minimum for modified server (tested toolchain 1.26.8); dependency/license/security review, root module pinning, controller lifetime ownership and actual adapter implementation/tests remain pending. See sqlite-feasibility.md. No merge or deployment.
