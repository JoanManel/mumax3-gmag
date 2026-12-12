# Real server and mock integration — M2 software slice

Date: 2026-12-11. Base: 39aa34bc2e4f92ea4962453e8079c0dd46f5e9cf. This slice exercises actual built MuMax-server executables and the standalone mock-mumax subprocess on hosted Linux and Windows, without CUDA or laboratory equipment.

## Changes and decisions

- main.go adds opt-in -listen-only: use explicit -l IP/port and do not bind additional interfaces or select an address from scan results. Default behavior is preserved. The integration harness binds 127.0.0.1 and scans only that address and a specified port. This flag restricts listeners, not outbound access or authentication; it is not a network sandbox. Disposable GitHub-hosted runners, temporary directories and loopback fixtures are used. No production addresses or data.
- que.go constructs job IDs using filepath.ToSlash(path) at the origin. Job identifiers are HTTP-style paths, not native filesystem paths. On Windows this corrects native separators before the ID is stored or returned. Do not silently rewrite IDs from an unmodified legacy peer on the compute side. No change to physical directory names or simulator.
- hosted_integration_test.go launches actual server executables. TestHostedCanonicalOriginClaim submits two jobs in a nested directory, confirms original queue/RPC handler accepts POST GiveJob and the guarded claim adapter commits a canonical ID to SQLite, then confirms no queued grant remains. These granted fixtures are not executed in this test. TestHostedTwoNodeExecution launches a zero-GPU origin and a one-virtual-GPU compute node, uses the original compute loop to launch the standalone mock, waits for its start barrier, verifies exitstatus is not prematurely present, releases it, and verifies origin exitstatus 0, FINISHED/OK, host, start, alive, duration, stdout and explicitly synthetic result. A further claim returns empty. No assertion of global exactly-once behavior.
- The controlled GPU manager is not wired into the original compute loop. The original process, heartbeat, publication and watchdog behavior remains unchanged.

## Actual evidence

Go 1.26.8 amd64 on Linux and Windows, CGO_ENABLED=0. Workflow builds actual server and mock, invokes integration tests with absolute executable paths, runs the existing 7 schema tests and 30 top-level Go regression entries (one child-process helper), go vet and verifies pinned modules. No race detector in this integration workflow; earlier isolated race tests remain separate evidence.

Baseline with listener restriction but native origin path generation: commit 90986f81c0ef3741c046d85e296f87f0d2b00ea5, CI [48888714506](https://github.com/JoanManel/mumax3-gmag/actions/runs/48888714506), both jobs successful. Linux job 150349312940: actual guarded POST accepted, two-node mock execution completed, 2 tests passed (2.233 s total). Windows job 150349312359: observed ID host:port/user\\nested\\a.mx3; the second guarded claim was rejected and retained as uncertain. The observation test passed; two-node execution intentionally skipped pending fix. This confirms the path mismatch in the built source on hosted Windows, not the exact deployed binaries.

Corrected candidate commit 523f482bb12415c230d058f9970768c5f0137131, CI [48889128246](https://github.com/JoanManel/mumax3-gmag/actions/runs/48889128246), both jobs completed success; actual logs inspected.
- Linux job 150350745555: canonical ID and guarded POST accepted (0.13 s); two-node execution passed (2.16 s); package 2.297 s.
- Windows job 150350744937: canonical ID and guarded POST accepted (0.30 s); two-node execution passed (2.39 s); package 2.709 s.
- Both platforms passed schema/regression tests, vet and module verification, server/mock builds. No skipped integration test in this corrected run. Synthetic output only; no physical GPU or numerical simulation validation.

## Limits and next gate

M2 normal-path same-OS loopback software interoperability is now demonstrated. No mixed-OS network, unmodified deployed binary interoperability, real GPU, partition, long-running or abnormal publication tests. Original watchdog can requeue after missing heartbeat and remove output; Process.Run ignores several publication errors and stops a ticker without joining its goroutine. These are source-reviewed remaining risks, not observed failures in this test. The tests use short synthetic jobs and do not exercise heartbeat expiry. Listener flag does not secure legacy unauthenticated RPC/httpfs. Production hardening and dependency review remain pending. No new controls or deployment.

Next: define a checked execution/finalization contract using existing httpfs with bounded requests, checked errors, process exit observation and a heartbeat loop that is stopped and joined before final acknowledgement. Test failure and cancellation paths against the actual origin; ensure no unsafe automatic requeue/release under uncertainty and design evidence-based recovery/fencing. Only then integrate controlled compute mode. Preserve old scheduler behavior until explicitly selected and validated. Reversal before deployment is reverting these reviewed source additions; no state migration or production files affected.
