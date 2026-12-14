# Ordinary protected job actions — T3a/T3b

The legacy server remains unchanged. Protected origin can opt in using
`"DashboardJobActions": true` in its private server JSON (or the protected
origin flag -dashboard-job-actions). Default false. The existing dashboard
administrator bearer or explicit trusted browser scope may then use the
new ordinary POST routes; same-origin and direct-client checks still apply.
No allocation or worker/recovery authority is granted. Existing
/gmag/v1/reload remains administrator-only.

## Reload queue

Rebuild the origin queue from the existing scheduler's directory scan,
under its queue lock, then refresh browser history. No job reservation is
released or granted by this operation. New grants already rescan the queue.
Hidden directories, including interrupted rerun staging, are excluded from
both history and scheduler.

## Run again (original inputs)

A completed protected attempt (successful or failed) with a retained frozen
input snapshot and original publication metadata can be cloned into a
new job path. The current editable original script is NOT used. The
original filename, original auxiliary relative paths and exact bytes from
the snapshot are copied and verified against their recorded SHA-256
inventory; the declaration is reconstructed. The prior publication
metadata and canonical provenance in both retained staging and final
output must agree with the snapshot. This is not a full verification of
all old scientific output bytes. No fallback to changed live inputs.
Unrecorded legacy outputs or missing/corrupt snapshot/metadata are rejected.

The new job is a sibling directory below the source job's parent:
gmag-rerun-<32 lowercase hexadecimal request ID>/<original script filename>.
A hidden .gmag-rerun.json records source operation, manifest and inventory.
The old input, results, grants and receipts are unchanged. The new job
receives its own grant only when normal admission and scheduling permit.
This is a new run, not reopening the old operation or promising identical
physics (relative declared inputs preserved; external undeclared state,
engine changes or non-deterministic scripts are not controlled).

The browser confirms intent and generates a new 128-bit request ID. The
server checks the destination reservation and creates an exclusive hidden
sibling directory, verifies each copied byte, flushes and uses the existing
native atomic no-replace installation. Interrupted copies remain hidden
for operator inspection; no automatic recursive removal. Duplicate ID
cannot overwrite a visible or hidden destination. An ambiguous response
requires fresh history inspection, not automatic retry. A new ID requests
a separate execution. The synchronous action holds the origin queue lock
while cloning, with a 15-second contextual copy budget and the existing
4 GiB frozen-input ceiling; filesystem calls may exceed deadlines and
large inputs may need offline staging. Heartbeats and file transport do
not use this queue lock. As elsewhere the root and retained stage are
trusted operator-owned storage; do not independently edit during actions.

## Explicit operator Kill — first termination block

Enable `SimulationKill: true` and `SimulationGUI: true` in the worker's
private configuration. Disabled by default. Local worker displays a
Kill link for the exact live operation. The origin may link to the remote
confirmation page for mapped active grants when DashboardJobActions is
on; the worker independently enforces its own opt-in and trusted TLS
client policy. The confirmation page identifies job, GPU and operation.
GET never terminates. POST requires a same-origin explicit confirmation.
No process identifier or native authority is supplied by the browser.

After exclusive durable abort intent, use the held cgroup.kill (Linux)
or TerminateJobObject (Windows) on that one native containment. Never
reopen authority from a name, use a stale PID, or fall back to host-wide
signalling. No automatic retry. A successful response acknowledges the
native request only; it is not completion. Preserve the existing wait
for an empty contained tree and successful authority close. Persist a
separate abort observation with requested/issued/tree-empty facts.
No normal child exit code, completion receipt or publication is invented.
The ordinary recovery path does not accept abort evidence as a normal
terminal receipt. The GPU token is deliberately retained uncertain and
cannot admit another job. The origin may still show an active retained
grant; the stale GUI/Kill URL will fail. This is a conservative interim
state, NOT finished operational Kill parity. A separate verified abort
finalization/reconciliation block is required before routine use can
resume scheduling. Keep the feature off outside isolated tests until then.
A lost HTTP response requires inspecting worker status, not repeating Kill.
A failed native termination may leave the job running until it exits.
The partial output remains in private staging; no ordinary result removal.
The enabled kill policy is part of the managed effective fingerprint; use
new enrollment, never change an existing authority. No coordination wire
changes; ordinary deny and shutdown never invoke termination.

## Not implemented yet

Verified aborted-attempt publication and release, same-path destructive
requeue, rm and automatic watchdog requeue remain unavailable. Result retirement must preserve
the canonical publication while workers may still reconcile a lost
receipt; moving/deleting it would invalidate their verification path.
No automatic retry of uncertain operations. The existing engine GUI
remains available as configured, with its native interactive behavior.
No physical or production changes.
