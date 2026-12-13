# Recovery and reconciliation — implementation plan

Status: phase 2 design checkpoint, 2026-12-13. No new recovery mutation is implemented or authorized here. Applies to protected origin and controlled workers in both standalone and managed mode. Legacy GiveJob and watchdog do not provide equivalent durable evidence and are excluded from automated recovery.

## Reviewed implementation

- gpucontrol/durable.go: openMode restores exact inventory, marks unfinished activity uncertain, and sets a recovery fence for dirty/recovery state. applyLocked blocks ordinary mutations under recovery. Close cannot record a clean checkpoint with outstanding operations or unresolved recovery. Managed continuity and effective configuration checks are independent of normal activity.
- gpucontrol/coordination_view.go: coordinationGateLocked refuses ordinary status/receipt projections under recovery, unhealthy continuity or invalid enrollment. Do not bypass this gate or fabricate a healthy response for the external adapter.
- protectedworker/worker.go: durable BeginClaim precedes grant RPC; exact peer descriptor and operation token are retained. The normal worker saves exclusive log, measured report and publication receipt in private spool, but a crash can occur before any of these are written. MarkUncertain retains the operation; Complete follows contained process-tree quiescence and verified publication. Existing spool artifacts are evidence, not by themselves a recovery authority.
- origingrant/ledger.go and protected_origin.go: origin has durable no_grant, active, uncertain, sealed, installing and completed records; authenticated query and same-identity publication replay already exist. Origin publication can explicitly resume certain installing states with manifest and no-overwrite checks. Historical completion/query is not fresh verification of final bytes. An absent query record is not a durable refusal, especially with a delayed request or lost lineage.
- continuity witness and enrollment: mismatch, old backup, missing state or unknown authority cannot be repaired by fresh initialization over existing state. GPUadmin decides physical reservations and handovers; MuMax only certifies its own operation when evidence permits.

## Recovery matrix (conservative proposed policy)

| Evidence observed | Initial handling | Future completion condition |
| --- | --- | --- |
| Claim response lost; exact origin no_grant record | Retain token while collecting | Trusted identical origin lineage, worker/GPU/operation identity, exact durable refusal, no local process/attempt |
| Claim query absent, timeout, auth failure or identity mismatch | Block | No automatic clearance; explicit authoritative evidence required |
| Origin active or uncertain | Block; preserve input, spool and reservation | Separate policy for operator-assisted resolution; never automatically rerun or release |
| Origin sealed/installing | Preserve staging and destination | Exact verified terminal report, quiescence and same-identity publication checks; explicit authorized replay only |
| Origin completed | Historical result is evidence, not release | Verify current output manifest/receipt, exact operation and terminal identity, and local process-tree absence |
| Dirty epoch without live token | Global recovery fence | Verify complete state and continuity plus process ownership evidence; no blanket reset |
| Lost/mismatched database, witness, enrollment or lineage | Stop and preserve evidence | Separate recovery/re-enrollment procedure, jointly reviewed with GPUadmin where managed |

Any missing, contradictory or stale evidence leaves the operation blocked. No deletion, automatic requeue, arbitrary command execution, overriding external permission, clearing an uncertain token by timeout, or new simulation execution during investigation. Recovery may establish a terminal result, but never independently authorize a GPU for another application. Preserve completed science and fair-share idempotency.

## Work packages

R1 — Read-only diagnostics (live slice validated; detached offline snapshot candidate, see [R1 diagnostics](recovery-diagnostics.md)). Define a bounded, deterministic recovery report from existing local durable state: recovery fence, health, operation identity, configured peer identity, activity, uncertainty, retained spool artifact presence and explicitly unknown evidence. Keep private details restricted to authenticated local diagnostics. No network calls from manager locks, no origin query or file modification in the first slice, no automatic recovery on startup, no change to gmag-gpu-control/1. Consider an offline inspector for cases where the runtime cannot open state, but it must not open a second writable authority or weaken locks. Unit tests for clean/dirty, missing and malformed evidence, identity mismatch, multi-GPU and credential redaction; compare database and witness before/after inspection.

R2 — Evidence collection (R2a explicit origin query and R2b local spool verification candidates; R2c1 publication observation validated; R2c2a historical containment evidence candidate; R2c2b retained Linux cgroup observation candidate; Windows named-object observation (last-handle limitation); detached offline artifact evidence candidate; see [origin evidence](recovery-origin-evidence.md)). Add explicitly requested, bounded, authenticated read-only origin query using the pinned peer descriptor (address, origin ID, worker identity, TLS trust digest); validate response and exact token. Inspect spool using confined paths and validate report/log/receipt. Add a native process-tree observation contract; PID absence or GPU utilization alone is insufficient. Verify final result bytes through the existing protected publication mechanism or a separately scoped read-only proof path. Keep historical evidence distinct from fresh evidence. Reject ambiguous results; no mutating retries.

R3 — Recovery proposal and commit (R3a narrow healthy-epoch denied-claim candidate, see [reconciliation](reconciliation.md)). Define narrow, auditable transitions for proven no-grant and verified completed publication first. Review whether persistent schema changes are necessary before implementation. Bind evidence to exact stored token, current revision, enrollment and recovery epoch, recheck under the authority lock before atomic commit. Preserve desired permission and external receipts. No partial grouped authorization, revision rollback or implicit reauthorization. Reconcile all outstanding operations before clearing a global dirty-epoch fence. Interrupted recovery must remain fail-closed and idempotent. Explicit local recovery authorization must not create manual managed allocation controls. A new endpoint, if needed, requires authentication and separate design review.

R4 — Publication fault recovery. Use the existing no-overwrite publication replay under the exact identity only when the reviewed policy permits. Test failure before copy, after copy, after rename, before ledger commit, after commit/response loss, conflicting destination, tampered manifest and partial upload. Preserve scientific files and charge fair-share once.

R5 — Unrecoverable state, backup and migration. Design a separate quiescent, operator-authorized procedure for lost lineages, witness mismatch, restored DB and mode/root changes. No generic force-clear command. Joint review of managed authority changes with GPUadmin, without unilateral contract changes.

## Acceptance strategy

Start with unit tests and isolated native Go/SQLite processes on Linux and Windows; use deterministic barriers and simulated faults. Demonstrate that read-only diagnosis cannot mutate permission, journal, witness or result files. Stale/forged evidence, concurrent permission changes, concurrent recovery attempts, wrong token, partial commit and restart must not release a GPU or create a duplicate job. Include genuine protected origin/worker fixtures and mock simulator publication. Real power loss, actual CUDA/process context, service-manager and M7 acceptance require separate operator authorization. Recovery remains incomplete until the applicable gates pass.
