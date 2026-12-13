# S3 — Large scientific results

## S3a — Separate request budgets

Existing output copy, append, worker log upload, manifest hashing and installation stream file contents. The upstream engine/httpfs client is unchanged; its read buffering and per-call allocation are not claimed to be constant memory. The old single request timeout also covered multi-GiB file transfer, input preparation, seal and publish. In addition, heartbeat was queued behind the attempt file lock, so a valid large write could cause a false heartbeat failure.

Optional worker JSON BulkTimeout (Go duration, at least RequestTimeout) applies to input preparation, attempt proxy file requests, proxy shutdown, log upload, seal and publish. Missing uses RequestTimeout. Separate HTTP client copy for terminal calls; same pinned trust, no redirects, no retries. Ordinary grant, ready, heartbeat and recovery queries retain their existing budgets. On the protected origin, optional -protected-origin-bulk-timeout or BulkTimeout in external server JSON must be at least IOTimeout; default zero inherits existing behavior. Extend native read/write deadlines only after worker authentication for file/log/seal/publish; header/TLS handshake and normal requests retain their budgets. Example, not operational default: RequestTimeout/IOTimeout 30s and BulkTimeout 30m on both ends. Deadlines are absolute per HTTP request, not progress-based or simulation lifetime. Disk I/O may continue after a client timeout; an unknown outcome is never completion authority. No process kill or blind retry.

Heartbeat now goes directly to the existing transactional active-record ledger update, which serializes with seal and uncertain transitions. It neither touches files nor grants access. File/seal/publish still use the per-attempt lock. No global queue lock across bulk I/O. A changed nondefault managed bulk timeout is included in the effective enrollment fingerprint; absent or equal preserves the previous descriptor. Do not edit an enrolled production config to bypass that guard.

## Remaining S3b

Bounded synchronous recovery diagnostics (256 MiB/8192 entries, five seconds) are unchanged; large verified publication recovery needs a separately reviewed bounded maintenance path, not increasing every diagnostic request or automatically retrying. Actual large-file/large-count stress, disk-full and network fault measurements, memory bounds of the upstream engine and mixed-OS CUDA tests remain required. No claim of unlimited transfer or physical acceptance.
