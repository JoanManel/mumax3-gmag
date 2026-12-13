"""Checkpoint schema, real SQLite; not a file durability test."""
import pathlib
import sqlite3
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3] / 'cmd/mumax3-server/internal/gpucontrol'
SCHEMAS = [(ROOT / name).read_text() for name in ('schema.sql', 'schema_v2.sql', 'schema_v3.sql', 'schema_v4.sql', 'schema_v5.sql')]


class CheckpointSchemaTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:', isolation_level=None)
        self.addCleanup(self.db.close)
        self.db.executescript('BEGIN;\n' + '\n'.join(SCHEMAS) + '\nCOMMIT;')
        self.db.execute("INSERT INTO metadata VALUES (1,5,?,0,0,1,0,0)", ('a'*32,))
        self.db.execute("INSERT INTO continuity_checkpoint VALUES (1,?,?)", ('b'*32,'c'*64))

    def test_checkpoint_constraints(self):
        for sql in ('UPDATE metadata SET schema_version=4', "UPDATE continuity_checkpoint SET checkpoint_id='bad'", "UPDATE continuity_checkpoint SET digest='bad'", "UPDATE continuity_checkpoint SET singleton=2"):
            with self.assertRaises(sqlite3.IntegrityError): self.db.execute(sql)
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))

    def test_checkpoint_and_clean_atomic(self):
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE metadata SET revision=1,controller_dirty=0')
        self.db.execute('UPDATE continuity_checkpoint SET checkpoint_id=?,digest=?', ('d'*32,'e'*64))
        self.db.execute('ROLLBACK')
        self.assertEqual(self.db.execute('SELECT revision,controller_dirty FROM metadata').fetchone(), (0,1))
        self.assertEqual(self.db.execute('SELECT checkpoint_id,digest FROM continuity_checkpoint').fetchone(), ('b'*32,'c'*64))

    def test_no_v4_migration(self):
        with sqlite3.connect(':memory:') as db:
            db.executescript('\n'.join(SCHEMAS[:4]))
            db.execute("INSERT INTO metadata VALUES (1,4,?,0,0,0,0,0)", ('a'*32,))
            db.commit()
            with self.assertRaises(sqlite3.IntegrityError): db.executescript('BEGIN;\n'+SCHEMAS[4]+'\nCOMMIT;')
            db.rollback()
            self.assertEqual(db.execute('SELECT schema_version FROM metadata').fetchone(), (4,))


if __name__ == '__main__': unittest.main(verbosity=2)
