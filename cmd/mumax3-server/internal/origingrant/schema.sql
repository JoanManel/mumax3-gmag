CREATE TABLE origin_metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton=1),
    version INTEGER NOT NULL CHECK (version=1),
    origin_id TEXT NOT NULL CHECK (length(origin_id)=32),
    job_root TEXT NOT NULL CHECK (length(job_root)>0)
) STRICT;

CREATE TABLE grants (
    operation_id TEXT PRIMARY KEY NOT NULL CHECK (length(operation_id)=32),
    worker TEXT NOT NULL CHECK (length(worker)>0),
    gpu_uuid TEXT NOT NULL CHECK (length(gpu_uuid)>0),
    job_path TEXT,
    job_key TEXT UNIQUE,
    state TEXT NOT NULL CHECK (state IN ('no_grant','active','uncertain','completed')),
    exit_status INTEGER CHECK (exit_status IN (0,1)),
    diagnostic TEXT NOT NULL DEFAULT '',
    CHECK ((state='no_grant' AND job_path IS NULL AND job_key IS NULL)
        OR (state<>'no_grant' AND length(job_path)>0 AND job_path IS NOT NULL AND length(job_key)>0 AND job_key IS NOT NULL)),
    CHECK ((state='completed' AND exit_status IS NOT NULL)
        OR (state<>'completed' AND exit_status IS NULL)),
    CHECK ((state='uncertain' AND length(trim(diagnostic))>0)
        OR (state<>'uncertain' AND diagnostic=''))
) STRICT;
