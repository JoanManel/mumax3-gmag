"""Schema-only tests with Python's real SQLite engine; no Go driver or GPU needed."""
import pathlib
import sqlite3
import tempfile
import unittest
import uuid

SCHEMA = (pathlib.Path(__file__).resolve().parents[3] / 'cmd/mumax3-server/internal/gpucontrol/schema.sql').read_text(encoding='utf-8')


def connect(path):
    conn = sqlite3.connect(path, timeout=1, isolation_level=None)
    conn.execute('PRAGMA foreign_keys=ON')
    conn.execute('PRAGMA synchronous=EXTRA')
    assert conn.execute('PRAGMA journal_mode=DELETE').fetchone()[0] == 'delete'
    assert conn.execute('PRAGMA synchronous').fetchone()[0] == 3
    assert conn.execute('PRAGMA foreign_keys').fetchone()[0] == 1
    return conn


class SchemaTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.path = pathlib.Path(self.tmp.name) / 'state.sqlite3'
        self.db = connect(self.path)
        self.db.executescript('BEGIN;\n' + SCHEMA + '\nCOMMIT;')
        self.db.execute('INSERT INTO metadata VALUES (1, 1, ?, 0, 0, 0, 0)', (uuid.uuid4().hex,))
        self.sequence = 0
        self.db.executemany('INSERT INTO gpus(uuid,ordinal) VALUES (?,?)', [('GPU-a',0),('GPU-b',1)])

    def tearDown(self):
        self.db.close()
        self.tmp.cleanup()

    def claim(self, gpu='GPU-a', token='operation-a'):
        self.sequence += 1
        self.db.execute("INSERT INTO operations(gpu_uuid,operation_id,sequence,phase,peer) VALUES (?,?,?,'claiming','peer-a')", (gpu,token,self.sequence))

    def test_inventory_and_defaults(self):
        self.assertEqual(self.db.execute('SELECT logically_eligible,logically_drained FROM gpu_status ORDER BY uuid').fetchall(), [(0,1),(0,1)])
        for sql in ["INSERT INTO gpus VALUES ('GPU-a',2,0)", "INSERT INTO gpus VALUES ('GPU-c',1,0)", "INSERT INTO gpus VALUES ('',2,0)", "INSERT INTO gpus VALUES ('GPU-c',-1,0)", "UPDATE gpus SET enabled=2"]:
            with self.assertRaises(sqlite3.IntegrityError): self.db.execute(sql)

    def test_operation_uniqueness_and_foreign_key(self):
        self.claim()
        for args in [('GPU-a','operation-b'),('GPU-b','operation-a'),('unknown','operation-c')]:
            with self.assertRaises(sqlite3.IntegrityError): self.claim(*args)
        with self.assertRaises(sqlite3.IntegrityError): self.db.execute("DELETE FROM gpus WHERE uuid='GPU-a'")

    def test_phase_and_uncertainty_constraints(self):
        self.claim()
        for sql in ["UPDATE operations SET phase='idle'", "UPDATE operations SET phase='running'", "UPDATE operations SET uncertain=1", "UPDATE operations SET diagnostic='unexpected'", "UPDATE operations SET job_id=' '"]:
            with self.assertRaises(sqlite3.IntegrityError): self.db.execute(sql)
        self.db.execute("UPDATE operations SET phase='running',job_id='job-a'")
        self.db.execute("UPDATE operations SET phase='finishing'")
        self.db.execute("UPDATE operations SET uncertain=1,diagnostic='publication uncertain'")
        self.assertEqual(self.db.execute("SELECT logically_drained,uncertain FROM gpu_status WHERE uuid='GPU-a'").fetchone(),(0,1))

    def test_atomic_drain_and_rollback(self):
        self.db.execute('UPDATE gpus SET enabled=1')
        self.claim()
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE gpus SET enabled=0')
        self.db.execute('UPDATE metadata SET revision=revision+1')
        self.db.execute('ROLLBACK')
        self.assertEqual(self.db.execute('SELECT sum(enabled) FROM gpus').fetchone()[0],2)
        self.assertEqual(self.db.execute('SELECT revision FROM metadata').fetchone()[0],0)
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute('UPDATE gpus SET enabled=0')
        self.db.execute('UPDATE metadata SET revision=revision+1')
        self.db.execute('COMMIT')
        self.assertEqual(self.db.execute('SELECT logically_drained FROM gpu_status ORDER BY uuid').fetchall(),[(0,),(1,)])

    def test_reopen_preserves_operation_and_permission(self):
        self.claim()
        self.db.execute("UPDATE gpus SET enabled=1 WHERE uuid='GPU-a'")
        self.db.close()
        self.db = connect(self.path)
        self.assertEqual(self.db.execute("SELECT enabled,activity,operation_id,logically_eligible FROM gpu_status WHERE uuid='GPU-a'").fetchone(),(1,'claiming','operation-a',0))
        # Illustrative recovery transaction. Not an implemented Go startup path.
        self.db.execute('BEGIN IMMEDIATE')
        self.db.execute("UPDATE operations SET uncertain=1, diagnostic='unfinished operation at restart' WHERE uncertain=0")
        self.db.execute('UPDATE metadata SET revision=revision+1')
        self.db.execute('COMMIT')
        self.assertEqual(self.db.execute("SELECT uncertain,logically_eligible,logically_drained FROM gpu_status WHERE uuid='GPU-a'").fetchone(),(1,0,0))

    def test_writer_serialization_not_lifetime_ownership(self):
        other=connect(self.path)
        try:
            self.db.execute('BEGIN IMMEDIATE')
            other.execute('PRAGMA busy_timeout=0')
            with self.assertRaises(sqlite3.OperationalError): other.execute('BEGIN IMMEDIATE')
            self.db.execute('ROLLBACK')
            # Both connections can acquire successive transactions: this is not
            # an exclusive lifetime controller lock.
            other.execute('BEGIN IMMEDIATE')
            other.execute('ROLLBACK')
        finally:
            other.close()

    def test_integrity(self):
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchall(), [('ok',)])
        self.assertEqual(self.db.execute('PRAGMA foreign_key_check').fetchall(), [])


if __name__ == '__main__':
    unittest.main(verbosity=2)
