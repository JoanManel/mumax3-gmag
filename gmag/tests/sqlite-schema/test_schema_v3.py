"""Receipt schema constraints and transaction tests using real SQLite."""
import pathlib
import sqlite3
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3] / 'cmd/mumax3-server/internal/gpucontrol'
SCHEMAS = [ROOT / name for name in ('schema.sql', 'schema_v2.sql', 'schema_v3.sql')]
STORE_ID = 'a' * 32
OP_ID = 'b' * 32
DIGEST = 'c' * 64


class ReceiptSchemaTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:', isolation_level=None)
        self.addCleanup(self.db.close)
        self.db.execute('PRAGMA foreign_keys=ON')
        self.db.executescript('BEGIN;\n' + '\n'.join(p.read_text(encoding='utf-8') for p in SCHEMAS) + '\nCOMMIT;')
        self.db.execute('INSERT INTO metadata(singleton,schema_version,store_id,revision,sequence,controller_dirty,recovery_required) VALUES (1,3,?,0,0,1,0)', (STORE_ID,))
        self.db.execute("INSERT INTO gpus(uuid,slot,enabled,managed) VALUES ('GPU-a',0,1,1),('GPU-b',1,1,1)")

    def receipt(self, operation=OP_ID, recipient=STORE_ID, digest=DIGEST, before=0, after=1):
        self.db.execute('INSERT INTO external_receipts VALUES (?,?,?,?,?)', (operation, recipient, digest, before, after))

    def test_revision_and_version(self):
        self.assertEqual(self.db.execute('SELECT schema_version,revision,control_revision FROM metadata').fetchone(), (3, 0, 0))
        for sql in ('UPDATE metadata SET schema_version=2', 'UPDATE metadata SET control_revision=-1', 'UPDATE metadata SET control_revision=1'):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(sql)
        self.db.execute('UPDATE metadata SET revision=revision+1,control_revision=control_revision+1')
        self.db.execute('UPDATE metadata SET revision=revision+1')
        self.assertEqual(self.db.execute('SELECT revision,control_revision FROM metadata').fetchone(), (2, 1))

    def test_receipt_constraints(self):
        for args in (('x', STORE_ID, DIGEST, 0, 1), (OP_ID, 'f' * 31, DIGEST, 0, 1), (OP_ID, STORE_ID, 'G' * 64, 0, 1), (OP_ID, STORE_ID, DIGEST, -1, 0), (OP_ID, STORE_ID, DIGEST, 0, 2)):
            with self.assertRaises(sqlite3.IntegrityError):
                self.receipt(*args)
        self.receipt()
        for args in ((OP_ID, STORE_ID, DIGEST, 1, 2), ('d' * 32, STORE_ID, DIGEST, 0, 1)):
            with self.assertRaises(sqlite3.IntegrityError):
                self.receipt(*args)

    def test_group_and_receipt_commit(self):
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE metadata SET revision=revision+1,control_revision=control_revision+1')
        self.db.execute('UPDATE gpus SET external_allowed=1')
        self.receipt()
        self.db.execute('COMMIT')
        self.assertEqual(self.db.execute('SELECT sum(logically_eligible) FROM gpu_status').fetchone(), (2,))
        self.assertEqual(self.db.execute('SELECT control_revision FROM metadata').fetchone(), (1,))
        self.assertEqual(self.db.execute('SELECT recipient_id,digest,before_revision,after_revision FROM external_receipts').fetchone(), (STORE_ID, DIGEST, 0, 1))
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))

    def test_receipt_failure_rollback(self):
        self.db.execute("CREATE TRIGGER reject_receipt BEFORE INSERT ON external_receipts BEGIN SELECT RAISE(ABORT,'test'); END")
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE metadata SET revision=revision+1,control_revision=control_revision+1')
        self.db.execute('UPDATE gpus SET external_allowed=1')
        with self.assertRaises(sqlite3.IntegrityError):
            self.receipt()
        self.db.execute('ROLLBACK')
        self.assertEqual(self.db.execute('SELECT sum(external_allowed) FROM gpus').fetchone(), (0,))
        self.assertEqual(self.db.execute('SELECT revision,control_revision FROM metadata').fetchone(), (0, 0))
        self.assertEqual(self.db.execute('SELECT count(*) FROM external_receipts').fetchone(), (0,))


if __name__ == '__main__':
    unittest.main(verbosity=2)
