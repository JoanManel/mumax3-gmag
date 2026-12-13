"""Schema v4: enrolled development state only, real SQLite."""
import pathlib
import sqlite3
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3] / 'cmd/mumax3-server/internal/gpucontrol'
SCHEMAS = [(ROOT / name).read_text() for name in ('schema.sql', 'schema_v2.sql', 'schema_v3.sql', 'schema_v4.sql')]


class EnrolledSchemaTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:', isolation_level=None)
        self.addCleanup(self.db.close)
        self.db.execute('PRAGMA foreign_keys=ON')
        self.db.executescript('BEGIN;\n' + '\n'.join(SCHEMAS) + '\nCOMMIT;')
        self.db.execute("INSERT INTO metadata VALUES (1,4,?,0,0,1,0,0)", ('a'*32,))
        self.db.execute("INSERT INTO effective_enrollment VALUES (1,'mapping')")
        self.db.execute("INSERT INTO gpus(uuid,slot,enabled,managed) VALUES ('GPU-a',0,1,1),('GPU-b',1,1,1)")

    def receipt(self, body):
        self.db.execute('INSERT INTO external_receipts VALUES (?,?,?,?,?,?)', ('b'*32,'a'*32,'c'*64,0,1,body))

    def test_require_complete_body_and_mapping_singleton(self):
        for sql in ('UPDATE metadata SET schema_version=3', "INSERT INTO effective_enrollment VALUES (2,'x')"):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(sql)
        with self.assertRaises(sqlite3.IntegrityError): self.receipt('')
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))

    def test_wire_body_and_permission_atomic(self):
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE metadata SET revision=1,control_revision=1')
        self.db.execute('UPDATE gpus SET external_allowed=1')
        self.receipt('{"profile_id":"profile-a"}')
        self.db.execute('COMMIT')
        self.assertEqual(self.db.execute("SELECT json_extract(body,'$.profile_id') FROM external_receipts").fetchone(), ('profile-a',))
        self.assertEqual(self.db.execute('SELECT sum(logically_eligible) FROM gpu_status').fetchone(), (2,))

    def test_body_failure_rolls_back(self):
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE metadata SET revision=1,control_revision=1')
        self.db.execute('UPDATE gpus SET external_allowed=1')
        with self.assertRaises(sqlite3.IntegrityError): self.receipt('')
        self.db.execute('ROLLBACK')
        self.assertEqual(self.db.execute('SELECT revision,control_revision FROM metadata').fetchone(), (0,0))
        self.assertEqual(self.db.execute('SELECT sum(external_allowed) FROM gpus').fetchone(), (0,))

    def test_refuse_v3_populated_migration(self):
        with sqlite3.connect(':memory:') as db:
            db.executescript('\n'.join(SCHEMAS[:3]))
            db.execute("INSERT INTO metadata VALUES (1,3,?,0,0,0,0,0)", ('a'*32,))
            db.commit()
            with self.assertRaises(sqlite3.IntegrityError):
                db.executescript('BEGIN;\n' + SCHEMAS[3] + '\nCOMMIT;')
            db.rollback()
            self.assertEqual(db.execute('SELECT schema_version FROM metadata').fetchone(), (3,))


if __name__ == '__main__': unittest.main(verbosity=2)
