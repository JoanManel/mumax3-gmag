# Development roadmap — consolidated candidate

Status: 2026-12-13. This is the current work sequence, not a release approval. The numerical simulator remains unchanged. The external GPUadmin repository and its normative contract are independent; see [local control conformance](local-control-conformance.md).

## Phase 1 — candidate consolidation

The four open pull requests were checked against their exact bases and heads:

| PR | Base commit | Head commit | Ahead / behind | Files in comparison | CI |
| --- | --- | --- | --- | --- | --- |
| [#2](https://github.com/JoanManel/mumax3-gmag/pull/2) | 8027dff61ab2dbe84b63367faaa93e6a0658fd9a | 0af79e85a63d54c92a5afeee315f824812953c39 | 226 / 0 | 107 | [48951716664](https://github.com/JoanManel/mumax3-gmag/actions/runs/48951716664) |
| [#3](https://github.com/JoanManel/mumax3-gmag/pull/3) | 0af79e85a63d54c92a5afeee315f824812953c39 | bc9a95bb567c590fa854728087fede051f41053b | 31 / 0 | 62 | [49142052829](https://github.com/JoanManel/mumax3-gmag/actions/runs/49142052829) |
| [#4](https://github.com/JoanManel/mumax3-gmag/pull/4) | bc9a95bb567c590fa854728087fede051f41053b | 8395738d6d10489aeeaeb0ce668f82beacf5660a | 29 / 0 | 21 | [49144230231](https://github.com/JoanManel/mumax3-gmag/actions/runs/49144230231) |
| [#5](https://github.com/JoanManel/mumax3-gmag/pull/5) | 8395738d6d10489aeeaeb0ce668f82beacf5660a | 6f026d14d52ee378d474f3d66f4cc4d5c7709f75 | 3 / 0 | 9 | [49145320134](https://github.com/JoanManel/mumax3-gmag/actions/runs/49145320134) |

All four runs report success and GitHub reports all four PRs mergeable at these snapshots. Changed path inventories contain only server code, GMAG material, workflows, project instructions, module metadata or README paths; no numerical engine source was identified in these comparisons. This is a dependency/scope and evidence review, not a complete independent line-by-line security audit. PR #2 is ready for review; #3–#5 are drafts. No PR was merged.

The top candidate CI completed on Linux (job 151179515378) and Windows (job 151179515122). Both passed native Go and SQLite tests, vet, builds and hosted protected-origin/worker tests. Linux additionally passed the managed process smoke test, elevated native cgroup fixture and race detector; Linux-specific steps are intentionally skipped on Windows. The earlier Windows managed hosted fixture failure has been superseded by success at PR #4 and the top candidate. The earlier functional external configuration checkpoint 6f7bb7fc2727df306b9299628eba20a287f93d9e also passed CI 49145172185 on both OSes. No physical CUDA or production acceptance is inferred.

Suggested integration sequence after explicit operator approval: PR #2 into gmag-server, then #3, #4, #5, preserving ancestry and review boundaries. Recheck exact heads and CI before each integration, retarget descendants as necessary, and verify the resulting integrated tree and full native regression suite. Do not delete dependency branches until the stack is resolved. No force pushes. The final choice of merge strategy is pending operator approval. Further development can be stacked on the reviewed candidate without waiting for production deployment.

## Remaining work

| Phase | Deliverable | Exit gate |
| --- | --- | --- |
| 1 | Consolidated branch and evidence | Review completed; merge approval and integrated regression pending |
| 2 | Evidence-based recovery and reconciliation | See [recovery design](recovery-roadmap.md); no release on uncertainty |
| 3 | Scientific compatibility | Explicit read-only auxiliary input scope; actual engine I/O, large results and mixed-OS tests |
| 4 | User interface | See [UI requirements](ui-requirements.md); browser acceptance and protected-origin queue view |
| 5 | GPUadmin integration | Joint adapter/runtime contract tests; no new wire format or independent master authority |
| 6 | Installation and maintenance | Complete configuration templates, private credentials, native services, backup/restore and quiescent migration |
| 7 | Isolated physical acceptance | Operator-approved real CUDA, LAN/TLS, handover M7 and recovery tests on Linux/Windows |
| 8 | Public distribution | Reviewed source and binaries, reproducible hashes, license notices, instructions and known limits |

Phases 2 and 3 are the next development priorities. UI work must not bypass recovery or create an independent allocation path. Phase 5 can proceed jointly when the external local agent is ready. Phase 7 is a distinct operator gate; no testing on active production services. Version numbering is not final. Standalone distribution must not depend on GPUadmin availability or installation.

## Documentation authority

The original v0.1 design and development-slice documents are historical engineering evidence. The v1.0–v1.2 local-control contract and its conformance document supersede earlier statements that grant is not available or that managed manual controls are allowed. The old combined legacy invocation is retained for compatibility, not the protected standalone mode. Physical validation, operational migration and recovery are still open.

Phase 2 candidate implementation is stacked in PR #6. R5 covers detached evidence integrity and migration decision gates; joint managed recovery, full restoration and physical acceptance remain open. Proceed with phase 3 scientific compatibility without weakening those gates.

Phase 3 S1: explicit per-job auxiliary dependencies and private frozen input snapshot, see [scientific inputs](scientific-inputs.md). No engine change; publication provenance and real engine/large-output acceptance remain open.

Phase 3 S2 candidate: publication-bound input inventory through the existing output manifest and receipt. Historical publications remain unchanged; no full scientific reproducibility claim. See scientific-inputs.md.

Phase 3 S3a: optional separate authenticated bulk request budget and independent ledger heartbeat; S3b large-output recovery verification and stress validation remain open. See [large results](scientific-large-results.md).

S3b candidate: explicitly requested large verification and recovery using enrolled BulkTimeout; original fast diagnostic bounds unchanged. See scientific-large-results.md. Native and physical acceptance remain separate.

S4 candidate: actual upstream format decoding through protected transport, reproducible phase-7 scientific fixture and comparator. Direct os.Open CSV limitation documented; real cross-OS CUDA tests remain phase 7. See [scientific compatibility](scientific-compatibility.md). Next phase: UI, preserving the approved single-column user job history and standalone-only allocation controls.

Phase 4 U1: mode-aware worker dashboard and single-column legacy user history. U2: protected origin queue and result navigation. U3: real browser and scale acceptance. See ui-requirements.md.

U2a: protected origin administrator history projection and single-column history page. U2b: authorized result access; U3: real browser acceptance. See ui-requirements.md.

U2b candidate: authenticated read-only job-scoped result navigation; 64 MiB browser download limit, large files via authorized storage. U3 browser acceptance remains. No GPUadmin change.

U3 candidate: loaded-history filters, real-browser fixture and explicit refresh semantics. Actual browser/native acceptance remains separately recorded. Phase 5 joint GPUadmin integration follows.
