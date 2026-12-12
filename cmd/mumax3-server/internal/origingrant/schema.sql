CREATE TABLE origin_metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton=1),
    version INTEGER NOT NULL CHECK (version=4),
    origin_id TEXT NOT NULL CHECK (length(origin_id)=32),
    job_root TEXT NOT NULL CHECK (length(job_root)>0)
) STRICT;

CREATE TABLE grants (
    operation_id TEXT PRIMARY KEY NOT NULL CHECK (length(operation_id)=32),
    worker TEXT NOT NULL CHECK (length(worker)>0),
    gpu_uuid TEXT NOT NULL CHECK (length(gpu_uuid)>0),
    job_path TEXT,
    job_key TEXT UNIQUE,
    state TEXT NOT NULL CHECK (state IN ('no_grant','active','uncertain','sealed','installing','completed')),
    exit_status INTEGER CHECK (exit_status IN (0,1)),
    diagnostic TEXT NOT NULL DEFAULT '',
    grant_ns INTEGER NOT NULL DEFAULT 0 CHECK (grant_ns>=0),
    completed_ns INTEGER NOT NULL DEFAULT 0 CHECK (completed_ns>=0),
    terminal_start_ns INTEGER NOT NULL DEFAULT 0 CHECK (terminal_start_ns>=0),
    terminal_duration_ns INTEGER NOT NULL DEFAULT 0 CHECK (terminal_duration_ns>=0),
    terminal_exit_code INTEGER NOT NULL DEFAULT -1 CHECK (terminal_exit_code>=-1),
    terminal_log_sha256 TEXT NOT NULL DEFAULT '',
    terminal_log_bytes INTEGER NOT NULL DEFAULT 0 CHECK (terminal_log_bytes>=0),
    CHECK ((terminal_log_sha256='' AND terminal_start_ns=0 AND terminal_duration_ns=0 AND terminal_exit_code=-1 AND terminal_log_bytes=0) OR (length(terminal_log_sha256)=64 AND terminal_start_ns>0 AND terminal_duration_ns>0 AND terminal_exit_code>=0 AND state IN ('sealed','installing','completed'))),
    CHECK ((state='no_grant' AND grant_ns=0) OR (state<>'no_grant' AND grant_ns>0)),
    CHECK ((state='completed' AND completed_ns>0) OR (state<>'completed' AND completed_ns=0)),
    heartbeat_ns INTEGER NOT NULL DEFAULT 0 CHECK (heartbeat_ns>=0),
    manifest_sha256 TEXT NOT NULL DEFAULT '',
    manifest_files INTEGER NOT NULL DEFAULT 0 CHECK (manifest_files>=0),
    manifest_bytes INTEGER NOT NULL DEFAULT 0 CHECK (manifest_bytes>=0),
    CHECK ((state IN ('sealed','installing','completed') AND length(manifest_sha256)=64) OR (state NOT IN ('sealed','installing') AND manifest_sha256='' AND manifest_files=0 AND manifest_bytes=0)),
    CHECK ((state='no_grant' AND job_path IS NULL AND job_key IS NULL)
        OR (state<>'no_grant' AND length(job_path)>0 AND job_path IS NOT NULL AND length(job_key)>0 AND job_key IS NOT NULL)),
    CHECK ((state IN ('sealed','installing','completed') AND exit_status IS NOT NULL)
        OR (state NOT IN ('sealed','installing','completed') AND exit_status IS NULL)),
    CHECK ((state='uncertain' AND length(trim(diagnostic))>0)
        OR (state<>'uncertain' AND diagnostic=''))
) STRICT;
