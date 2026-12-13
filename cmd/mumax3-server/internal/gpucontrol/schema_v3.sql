-- Internal development schema, constructed only during fresh initialization.
-- No operational v1/v2 migration or downgrade is authorized by this file.
ALTER TABLE metadata RENAME TO metadata_v2;
CREATE TABLE metadata (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    schema_version INTEGER NOT NULL CHECK (schema_version = 3),
    store_id TEXT NOT NULL CHECK (length(trim(store_id)) > 0),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    controller_dirty INTEGER NOT NULL CHECK (controller_dirty IN (0, 1)),
    recovery_required INTEGER NOT NULL CHECK (recovery_required IN (0, 1)),
    control_revision INTEGER NOT NULL DEFAULT 0 CHECK (control_revision >= 0 AND control_revision <= revision)
) STRICT;
INSERT INTO metadata(singleton,schema_version,store_id,revision,sequence,controller_dirty,recovery_required)
    SELECT singleton,3,store_id,revision,sequence,controller_dirty,recovery_required FROM metadata_v2;
DROP TABLE metadata_v2;
CREATE TABLE external_receipts (
    operation_id TEXT PRIMARY KEY NOT NULL CHECK (length(operation_id)=32 AND operation_id NOT GLOB '*[^0-9a-f]*'),
    recipient_id TEXT NOT NULL CHECK (length(recipient_id)=32 AND recipient_id NOT GLOB '*[^0-9a-f]*'),
    digest TEXT NOT NULL CHECK (length(digest)=64 AND digest NOT GLOB '*[^0-9a-f]*'),
    before_revision INTEGER NOT NULL CHECK (before_revision >= 0),
    after_revision INTEGER NOT NULL UNIQUE CHECK (after_revision > before_revision AND after_revision - before_revision = 1)
) STRICT;
