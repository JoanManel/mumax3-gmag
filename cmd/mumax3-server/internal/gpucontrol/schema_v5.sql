-- Fresh continuity-protected enrolled development database only.
ALTER TABLE metadata RENAME TO metadata_v4;
CREATE TABLE metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    schema_version INTEGER NOT NULL CHECK (schema_version = 5),
    store_id TEXT NOT NULL CHECK (length(trim(store_id)) > 0),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    controller_dirty INTEGER NOT NULL CHECK (controller_dirty IN (0, 1)),
    recovery_required INTEGER NOT NULL CHECK (recovery_required IN (0, 1)),
    control_revision INTEGER NOT NULL DEFAULT 0 CHECK (control_revision >= 0 AND control_revision <= revision)
) STRICT;
-- Reject existing populated metadata; no migration is authorized here.
INSERT INTO metadata SELECT * FROM metadata_v4;
DROP TABLE metadata_v4;
CREATE TABLE continuity_checkpoint (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    checkpoint_id TEXT NOT NULL CHECK (length(checkpoint_id)=32 AND checkpoint_id NOT GLOB '*[^0-9a-f]*'),
    digest TEXT NOT NULL CHECK (length(digest)=64 AND digest NOT GLOB '*[^0-9a-f]*')
) STRICT;
