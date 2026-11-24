import io
import os
import tempfile
import unittest
from contextlib import redirect_stdout

from notes import cli, store


class NotesTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        store.PATH = os.path.join(self.dir, "n.json")

    def run_cli(self, *args):
        out = io.StringIO()
        with redirect_stdout(out):
            code = cli.main(list(args))
        return code, out.getvalue()

    def test_add_and_list(self):
        self.run_cli("add", "one")
        code, out = self.run_cli("list")
        self.assertEqual(code, 0)
        self.assertIn("one", out)


if __name__ == "__main__":
    unittest.main()
