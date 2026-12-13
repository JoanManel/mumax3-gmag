import tempfile
import unittest
from pathlib import Path
from prepare import prepare, ovf, png
from compare import compare

class FixtureTests(unittest.TestCase):
    def test_prepare(self):
        with tempfile.TemporaryDirectory() as tmp:
            a, b = Path(tmp)/"a", Path(tmp)/"b"
            self.assertEqual(prepare(a), prepare(b))
            self.assertEqual((a/"initial.ovf").read_bytes(), ovf())
            self.assertEqual((a/"geometry/mask.png").read_bytes(), png())
            with self.assertRaises(FileExistsError):
                prepare(a)

    def test_compare(self):
        with tempfile.TemporaryDirectory() as tmp:
            a,b = Path(tmp)/"a",Path(tmp)/"b"
            vector=ovf().decode("ascii")
            scalar=vector.replace("# valuedim: 3","# valuedim: 1").replace("1 0 0\n"*512, "1\n"*256+"0\n"*256)
            for path in (a,b):
                path.mkdir()
                (path/"geometry.ovf").write_text(scalar,encoding="ascii")
                for name in ("initial","final"):
                    (path/(name+".ovf")).write_text(vector,encoding="ascii")
                (path/"table.txt").write_text("# t (s)\tmx (1)\tmy (1)\tmz (1)\n0 1 0 0\n1e-10 0.9 0.1 0\n",encoding="ascii")
            self.assertTrue(compare(a,b)["passed"])
            (b/"final.ovf").write_text(vector.replace("1 0 0\n","0 1 0\n",1),encoding="ascii")
            self.assertFalse(compare(a,b)["passed"])
            (b/"final.ovf").write_text(vector.replace("1 0 0\n","nan 0 0\n",1),encoding="ascii")
            with self.assertRaises(ValueError):
                compare(a,b)
if __name__ == "__main__":
    unittest.main()
