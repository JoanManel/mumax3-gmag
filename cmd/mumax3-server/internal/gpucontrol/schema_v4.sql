-- Fresh enrolled development database only. Never apply to operational state.
ALTER TABLE metadata RENAME TO metadata_v3;
CREATE TABLE metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    schema_version INTEGER NOT NULL CHECK (schema_version = 4),
    store_id TEXT NOT NULL CHECK (length(trim(store_id)) > 0),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    controller_dirty INTEGER NOT NULL CHECK (controller_dirty IN (0, 1)),
    recovery_required INTEGER NOT NULL CHECK (recovery_required IN (0, 1)),
    control_revision INTEGER NOT NULL DEFAULT 0 CHECK (control_revision >= 0 AND control_revision <= revision)
) STRICT;
-- No copy: this schema is applied only before initial metadata insertion.
-- Refuse any populated v3 store rather than silently discarding it.
INSERT INTO metadata SELECT * FROM metadata_v3;
DROP TABLE metadata_v3;
CREATE TABLE effective_enrollment (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    canonical TEXT NOT NULL CHECK (length(canonical)>0)
) STRICT;
ALTER TABLE external_receipts ADD COLUMN body TEXT NOT NULL DEFAULT '';
CREATE TRIGGER require_wire_receipt BEFORE INSERT ON external_receipts
WHEN length(NEW.body)=0 BEGIN SELECT RAISE(ABORT,'wire receipt required'); END;
