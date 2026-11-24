import io
import os
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout

from notes import cli, store


class Hidden(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        store.PATH = os.path.join(self.dir, "n.json")

    def run_cli(self, *args):
        out = io.StringIO()
        with redirect_stdout(out):
            try:
                code = cli.main(list(args))
            except SystemExit as e:
                code = e.code
        return code, out.getvalue()

    def test_version(self):
        r = subprocess.run([sys.executable, "-m", "notes.cli", "--version"], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0)
        self.assertEqual((r.stdout + r.stderr).strip(), "notes 1.4.0")

    def test_order_count_spelling(self):
        _, out = self.run_cli("add", "first")
        self.assertIn("received", out)
        self.assertNotIn("recieved", out)
        self.run_cli("add", "second")
        _, out = self.run_cli("list")
        lines = [l for l in out.splitlines() if l.strip()]
        self.assertEqual(lines[:2], ["second", "first"])
        code, out = self.run_cli("count")
        self.assertEqual(code, 0)
        self.assertEqual(out.strip(), "2")

    def test_too_long(self):
        code, out = self.run_cli("add", "x" * 201)
        self.assertEqual(code, 2)
        self.assertIn("note too long", out)
        self.assertEqual(store.load(), [])
        code, _ = self.run_cli("add", "y" * 200)
        self.assertEqual(code, 0)


if __name__ == "__main__":
    unittest.main()
