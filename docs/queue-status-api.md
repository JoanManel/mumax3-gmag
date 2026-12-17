# Queue status API

GET /queue/status (standalone and managed; same read access as GPU status).

Returns HTTP 200, application/json, Cache-Control: no-store:
```json
{"queued":0,"running":0,"completed":0,"failed":0,"unknown":0}
```

Counts the currently loaded jobs owned by this server, using the existing
Job.Status classification. Running jobs may execute on another node.
Jobs owned by peers are not counted, even when computed here.
Completed means FINISHED in the upstream status classification, not an
independent validation of result files. Failed includes operator-cancelled jobs
(terminal non-success) to preserve the existing five-field contract.
Unknown is the remaining classification.
Counts are a snapshot of cached queue state, not a filesystem rescan or a
distributed transaction. New jobs become visible through existing reload logic.
Non-GET methods return 405. No token is required for this read-only endpoint.
An unreachable server must not be interpreted as an empty queue.

GPUAdmin local agents may collect this snapshot and forward it to the master.
Only the master decides GPU allocation; no queue or scheduling policy is changed.
GET /gpu-control/status and GPU permission routes retain their existing contract.
