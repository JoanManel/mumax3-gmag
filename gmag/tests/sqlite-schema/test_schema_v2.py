"""Schema v2 tests using real SQLite; no GPU or Go driver."""
import pathlib
import sqlite3
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3] / 'cmd/mumax3-server/internal/gpucontrol'
V1 = (ROOT / 'schema.sql').read_text(encoding='utf-8')
V2 = (ROOT / 'schema_v2.sql').read_text(encoding='utf-8')


class ManagedSchemaTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:', isolation_level=None)
        self.addCleanup(self.db.close)
        self.db.execute('PRAGMA foreign_keys=ON')
        self.db.executescript('BEGIN;\n' + V1 + '\n' + V2 + '\nCOMMIT;')
        self.db.execute("INSERT INTO metadata VALUES (1,2,'store',0,0,1,0)")
        self.db.execute("INSERT INTO gpus(uuid,slot,managed) VALUES ('GPU-a',0,1),('GPU-b',1,0)")

    def status(self, gpu='GPU-a'):
        return self.db.execute('SELECT logically_eligible,logically_drained,logically_external_drained FROM gpu_status WHERE uuid=?', (gpu,)).fetchone()

    def test_default_deny_and_unmanaged(self):
        self.db.execute('UPDATE gpus SET enabled=1')
        self.assertEqual(self.status(), (0, 0, 1))
        self.assertEqual(self.status('GPU-b'), (1, 0, 0))

    def test_version_and_permission_constraints(self):
        for sql in ('UPDATE metadata SET schema_version=1', 'UPDATE gpus SET managed=2', 'UPDATE gpus SET external_allowed=2', "UPDATE gpus SET external_allowed=1 WHERE uuid='GPU-b'"):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(sql)
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))
        self.assertEqual(self.db.execute('PRAGMA foreign_key_check').fetchall(), [])

    def test_independent_permissions(self):
        for manual in (0, 1):
            for external in (0, 1):
                self.db.execute("UPDATE gpus SET enabled=?,external_allowed=? WHERE uuid='GPU-a'", (manual, external))
                self.assertEqual(self.status(), (manual and external, 1-manual, 1-external))

    def test_pending_operation_prevents_drain(self):
        self.db.execute("INSERT INTO operations(gpu_uuid,operation_id,sequence,phase,peer) VALUES ('GPU-a','op',1,'claiming','peer')")
        self.assertEqual(self.status(), (0, 0, 0))
        self.db.execute("UPDATE operations SET uncertain=1,diagnostic='unknown'")
        self.assertEqual(self.status(), (0, 0, 0))
        self.assertEqual(self.db.execute('SELECT operation_id FROM operations').fetchone(), ('op',))

    def test_transaction_rollback(self):
        self.db.execute("UPDATE gpus SET enabled=1,external_allowed=1 WHERE uuid='GPU-a'")
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute("UPDATE gpus SET external_allowed=0 WHERE uuid='GPU-a'")
        self.db.execute('UPDATE metadata SET revision=revision+1')
        self.db.execute('ROLLBACK')
        self.assertEqual(self.status(), (1, 0, 0))
        self.assertEqual(self.db.execute('SELECT revision FROM metadata').fetchone(), (0,))


if __name__ == '__main__':
    unittest.main(verbosity=2)
