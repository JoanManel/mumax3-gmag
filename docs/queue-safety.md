# Distributed queue safety

The origin creates an exclusive `.mx3.gmag-reservation` sidecar before handing
out a job. It is not a new database. Reloading the queue or restarting the origin
does not discard the reservation. Completed output and its reservation are
retained until an explicit removal; the owner rejects removal of active or
uncertain work. Do not copy or delete reservation sidecars while workers may
still be active.

Heartbeats are written every 10 seconds. After 120 seconds without reliable
activity the origin checks the worker's JobActivity RPC. A positive reply
confirms activity; an absent process, timeout, or unsupported RPC is NOT proof
that a previous grant cannot still run. Such jobs remain UNKNOWN and are not
automatically reassigned. Successful or failed terminal output is preserved.
An operator Kill publishes a terminal cancelled exit status after process exit
and output closure. Previous gmag-stopped markers are also recognized as cancelled.
Partial output is retained, and only explicit Redo (the existing rm RPC) deletes
output and requeues the job. For older workers
or crashes without terminal evidence an operator must verify the old process
and any writers are gone, stop admissions, and archive the output and reservation
sidecar before reloading. Never recover uncertain work merely because a peer
is unreachable. No guarantee is made against external deletion or arbitrary
changes of the working directory or files.

Update every origin before enabling distributed computation; drain and stop old
workers before replacing binaries. Older origins still have their original
unsafe watchdog; mixed deployments are not a safety guarantee. Legacy workers
can report terminal exit status, but their older killed marker alone remains insufficient to establish
terminal state safely. No changes to GPU authorization or fair-share selection
policy are intended.

The UTC clock RPC is additive, and old time formats remain readable; metadata
write errors are logged and terminal publication follows output closure.
