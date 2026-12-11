# M3 — Durable admission state, first Linux backend

Date: 2026-12-11. Scope: isolated persistence layer around the previously tested in-memory admission state machine. Code and tests at commit 727444267e6fdf044d22f6adb7e06c137e1044dd. No scheduler integration or deployment.

## Design and invariants

- DurableManager delegates transitions to a private candidate copy of Manager under its transaction mutex. Only after a complete journal record is written and File.Sync succeeds is the candidate installed and success returned. Failed transitions do not write. An unsuccessfully committed BeginClaim returns a zero token.
- The append-only JSON-lines journal contains version, revision, sequence, complete device state and SHA-256 checksum of the serialized state. Replay checks record completeness, checksum, revision ordering, nondecreasing sequence, inventory validity and operation invariants. Initialization is explicit and exclusive, and cannot overwrite existing state. The journal path is absolute, in a pre-existing private local directory. Its owner is exclusive via a persistent O_EXCL lock file. Initialization and lock creation/removal synchronize the parent directory.
- A write/sync fault permanently blocks the current manager's new admission and drain acknowledgements; snapshots expose Healthy=false. The committed snapshot is retained in memory, and a lock is left behind on fault. An abandoned lock also blocks startup. No automatic lock breaking, journal truncation, repair or reconciliation.
- Clean close and reopen preserve desired permissions and sequence within one intact journal lineage. All outstanding operations are marked uncertain before reopening completes, retaining token, peer, phase and job ID if known. They are never automatically resumed or released. Exact inventory match is required; even an ordinal change currently causes refusal. Inventory migration is future work.
- No network I/O or process launch under the transaction mutex; local disk synchronization is intentionally serialized. The package does not prove that a GPU is physically free. Only the durable API may be used for future production admission, after remaining acceptance gates.
- The backend deliberately refuses non-Linux runtime use. Windows test compilation is not Windows persistence validation. Do not silently weaken durability requirements on another OS.

## Validation

Local isolated module at the same verified go.mod and prior M3 blobs (Linux amd64, Go 1.23.2). No complete server checkout, actual RPC or CUDA. Commands executed:
- gofmt -w on the three new Go files.
- go test -count=1 -v ./cmd/mumax3-server/internal/gpucontrol — PASS, 12 top-level tests, including six new durable tests and three unfinished-operation subtests; 0.049 s.
- go test -race -count=20 ./cmd/mumax3-server/internal/gpucontrol — PASS, 2.263 s.
- go vet ./cmd/mumax3-server/internal/gpucontrol — exit 0.
- CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o /tmp/gpucontrol-persistence-windows.test.exe ./cmd/mumax3-server/internal/gpucontrol — exit 0. Not executed on Windows.
- Published blobs fetched back and verified against local git hash-object: journal.go 73e93dc1628df1b6c060dbeecbfa5d8c6ef3f1eb, durable.go 30a9cef69ffa1a77f2d01d7163f26dac4f0bafa1, durable_test.go c6d20dd43c84756ffa63b4e44ce13e36fb63fca8.

New tests cover clean close/reopen, persistent permission and sequence, stale token rejection, unfinished claiming/running/finishing, durable drain-all, exclusive ownership, missing/existing state, incomplete tail, changed ordinal, and deterministic write failure by closing the file descriptor. This tests logical recovery, not abrupt process death, power loss or a real disk/controller failure. The write-failure test does not independently inject fsync failure.

## Limitations and next acceptance gates

This is a prototype, not a production-ready persistent store. A complete-record suffix rollback or restored old backup cannot be detected from this journal alone; tokens are unique within an intact lineage, not across unrelated or rolled-back journals. SHA-256 is integrity checking, not authentication. Assume private local filesystem, one canonical path and no external tampering; symlinks/hardlinks, network filesystems and external replacement are not supported or validated. The append-only journal grows without compaction. Need retention/checkpoint design, explicit recovery workflow for abandoned lock and corruption, independent fault injection (including sync and crash), tests for checksum/order corruption, Windows backend and runtime validation, and physical filesystem durability validation. No automatic removal of the lock or reset of journal is permitted as recovery. The in-memory API remains available for unit tests, not production admission. No integration with upstream compute loop, identity discovery, authenticated control, or reconciliation evidence yet.

Next: define a bounded, canonical local store and recovery contract for both operating systems, including journal lineage and stale-token protection; verify backend against crash and fault cases before integration. Design mock simulator and legacy RPC adapter with explicit uncertain outcomes. Retain all physical tests on laboratory nodes as deferred. No changes to upstream code or production files. Reversal is leaving this topic branch unmerged; there is no installed state to migrate or remove.
