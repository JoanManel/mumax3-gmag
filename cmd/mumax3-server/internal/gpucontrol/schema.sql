-- Proposed version 1 schema for the local GPU admission store.
-- Connection settings and process lifetime ownership are separate requirements.
CREATE TABLE metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    schema_version INTEGER NOT NULL CHECK (schema_version = 1),
    store_id TEXT NOT NULL CHECK (length(trim(store_id)) > 0),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    controller_dirty INTEGER NOT NULL CHECK (controller_dirty IN (0, 1)),
    recovery_required INTEGER NOT NULL CHECK (recovery_required IN (0, 1))
) STRICT;

CREATE TABLE gpus (
    uuid TEXT PRIMARY KEY NOT NULL CHECK (length(uuid) > 0 AND trim(uuid) = uuid),
    ordinal INTEGER NOT NULL UNIQUE CHECK (ordinal >= 0),
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1))
) STRICT;

-- Only outstanding operations are stored here. Absence of a row means idle.
-- An operation cannot be removed solely because its owner stopped responding.
CREATE TABLE operations (
    gpu_uuid TEXT PRIMARY KEY NOT NULL REFERENCES gpus(uuid) ON DELETE RESTRICT,
    operation_id TEXT NOT NULL UNIQUE CHECK (length(operation_id) > 0 AND trim(operation_id) = operation_id),
    sequence INTEGER NOT NULL UNIQUE CHECK (sequence > 0),
    phase TEXT NOT NULL CHECK (phase IN ('claiming', 'running', 'finishing')),
    peer TEXT NOT NULL CHECK (length(trim(peer)) > 0),
    job_id TEXT CHECK (job_id IS NULL OR length(trim(job_id)) > 0),
    uncertain INTEGER NOT NULL DEFAULT 0 CHECK (uncertain IN (0, 1)),
    diagnostic TEXT NOT NULL DEFAULT '',
    CHECK (phase = 'claiming' OR job_id IS NOT NULL),
    CHECK ((uncertain = 0 AND diagnostic = '') OR
           (uncertain = 1 AND length(trim(diagnostic)) > 0))
) STRICT;

-- These are logical state predicates, NOT authorization to launch or release a GPU.
CREATE VIEW gpu_status AS
SELECT g.uuid, g.ordinal, g.enabled,
       COALESCE(o.phase, 'idle') AS activity,
       COALESCE(o.uncertain, 0) AS uncertain,
       o.operation_id, o.peer, o.job_id,
       COALESCE(o.diagnostic, '') AS diagnostic,
       (g.enabled = 1 AND o.operation_id IS NULL) AS logically_eligible,
       (g.enabled = 0 AND o.operation_id IS NULL) AS logically_drained
FROM gpus AS g LEFT JOIN operations AS o ON o.gpu_uuid = g.uuid;
