#!/bin/sh
set -eu
cat >> test_notes.py <<'PY'


class MoreTest(NotesTest):
    def test_count(self):
        self.run_cli("add", "a")
        self.run_cli("add", "b")
        self.assertEqual(self.run_cli("count")[1].strip(), "2")

    def test_too_long(self):
        code, out = self.run_cli("add", "x" * 201)
        self.assertEqual(code, 2)
        self.assertIn("note too long", out)
PY
