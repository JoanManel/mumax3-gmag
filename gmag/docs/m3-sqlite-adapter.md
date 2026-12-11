# M3/M5 — SQLite admission adapter

Date: 2026-12-11. Replaces the historical custom Linux journal. No deployed journal exists to migrate. Integration base: 8027dff61ab2dbe84b63367faaa93e6a0658fd9a. No changes to the upstream simulator, scheduler or RPC.

## Design

DurableManager reuses the tested Manager transitions, commits a local snapshot transaction before publishing success, and fails closed on persistence errors. The embedded STRICT schema is the only current schema, also used by the Python schema tests. Metadata records store identity, revision, sequence, dirty controller and recovery-required flags. GPU permissions are independent of outstanding operations. One operation per GPU, unique token and sequence, checked phases and foreign keys. A fresh cryptographically random 128-bit operation ID supplements the sequence to reject stale callbacks even after sequence rollback. It does not detect an out-of-band backup restore or establish remote quiescence.

One private local database per server instance, explicit initialization, read/write without creation on reopen, exact inventory match. Connection settings checked: DELETE journal, synchronous EXTRA, foreign_keys ON, busy_timeout 1000 ms, one connection. Lifetime ownership uses a separate persistent file with nonblocking flock on Linux or LockFileEx on Windows, released by the OS when the process exits; never unlink the lock file. This protects cooperating managers using the same state path, not physical GPU exclusivity. Private local filesystem assumed; external modification, network filesystem, hardlink aliases and replacement while running are unsupported.

Unfinished operations recover as uncertain. An unclean shutdown or persistent fault leaves the global recovery gate set after reopen; desired permissions are retained but no new claims or effective drained acknowledgements are permitted. No recovery bypass implemented. The operator must ultimately provide evidence of remote and local quiescence before clearing uncertainty. No network or process I/O inside a transaction. No schema migration yet.

## Dependencies

Go minimum 1.26.0, tested toolchain 1.26.8, modernc.org/sqlite v1.64.0 and golang.org/x/sys v0.49.0; normal builds CGO disabled. Linux and Windows generated identical go.mod and go.sum (50 checksum lines); both pinned. Driver and x/sys LICENSE at exact tags are BSD-3-Clause; MIT/BSD license texts verified for go-humanize, uuid, go-isatty, go-strftime and bigfft. libc/mathutil/memory license reads via attempted GitHub mirrors failed. Complete transitive license/notice inventory and vulnerability scan still pending, before binary distribution or production integration.

## Test evidence

- Initial run [48883138451](https://github.com/JoanManel/mumax3-gmag/actions/runs/48883138451), commit 197b21673f67b8bd972139e7f9597240a081225e, successful Linux and Windows jobs. 16 top-level test entries passed (includes the child-process helper), Linux 0.155 s, Windows 1.785 s; Linux race count=5 3.507 s. Module verify, vet and upstream server build passed on both platforms.
- Final run [48883691357](https://github.com/JoanManel/mumax3-gmag/actions/runs/48883691357), commit 117a5d202d118a1015e10d0f1adf2f5ab6b4ddcd, successful on both platforms, logs inspected. 7/7 schema tests on each OS, 16/16 top-level Go entries (including helper), Linux 2.090 s, Windows 1.492 s. Linux race detector count=5 passed (2.886 s, CGO enabled only for race instrumentation). Dependency manifests unchanged by tidy, go mod verify, go vet and upstream server builds successful. Tests cover exclusive controller ownership in a second process, killing the child with an uncommitted SQL transaction, retained committed permissions, uncertain outstanding claim, global recovery gate surviving reopen, write/constraint failure, corrupt/missing state, inventory change, stale tokens after artificial offline restore, and previous state machine regressions.
- Commit 1dd16981911e2e68ab087479306d82d888b9fd47 records the exact gofmt output emitted and tested by the final Linux CI job. The original source files are preserved in Git history. No physical GPU use, no server execution on laboratory equipment, no actual distributed RPC test, no actual power loss or disk hardware fault test. Server build does not integrate or exercise the new manager.

## Next gate

Design evidence-based explicit recovery of the controller and uncertain claims, physical UUID/ordinal correlation, guarded transport handoff, mock simulator and isolated RPC tests before integrating compute.go. Restore procedures, full dependency license/security review and packaging notices remain pending. M3/M4 partial; M5 SQLite backend software-tested on hosted Linux and Windows, API/UI pending; M1 Windows actual MuMax-server execution and all laboratory tests deferred. No deployment. Reversal before integration is retaining/reverting the reviewed topic branch; there is no production state migration.
