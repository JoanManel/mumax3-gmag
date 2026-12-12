-- Apply only inside an exclusive, explicit initialization/upgrade transaction.
-- Existing rows start unmanaged; selection is made by the durable authority.
ALTER TABLE metadata RENAME TO metadata_v1;
CREATE TABLE metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    schema_version INTEGER NOT NULL CHECK (schema_version = 2),
    store_id TEXT NOT NULL CHECK (length(trim(store_id)) > 0),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    controller_dirty INTEGER NOT NULL CHECK (controller_dirty IN (0, 1)),
    recovery_required INTEGER NOT NULL CHECK (recovery_required IN (0, 1))
) STRICT;
INSERT INTO metadata SELECT singleton,2,store_id,revision,sequence,controller_dirty,recovery_required FROM metadata_v1;
DROP TABLE metadata_v1;
ALTER TABLE gpus ADD COLUMN managed INTEGER NOT NULL DEFAULT 0 CHECK (managed IN (0, 1));
ALTER TABLE gpus ADD COLUMN external_allowed INTEGER NOT NULL DEFAULT 0 CHECK (external_allowed IN (0, 1) AND external_allowed <= managed);
DROP VIEW gpu_status;
-- Logical predicates only; not evidence of physical availability or health.
CREATE VIEW gpu_status AS
SELECT g.uuid, g.slot, g.enabled, g.managed, g.external_allowed,
       COALESCE(o.phase, 'idle') AS activity,
       COALESCE(o.uncertain, 0) AS uncertain,
       o.operation_id, o.peer, o.job_id,
       COALESCE(o.diagnostic, '') AS diagnostic,
       (g.enabled = 1 AND (g.managed = 0 OR g.external_allowed = 1) AND o.operation_id IS NULL) AS logically_eligible,
       (g.enabled = 0 AND o.operation_id IS NULL) AS logically_drained,
       (g.managed = 1 AND g.external_allowed = 0 AND o.operation_id IS NULL) AS logically_external_drained
FROM gpus AS g LEFT JOIN operations AS o ON o.gpu_uuid = g.uuid;
