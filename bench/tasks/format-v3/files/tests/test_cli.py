import contextlib
import io
import os
import tempfile
import unittest

from recipes.cli import main


class Cli(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.path = os.path.join(d.name, 'book.json')

    def run_it(self, *args):
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
            code = main([self.path, *args])
        return code, out.getvalue()

    def test_add_and_list(self):
        self.assertEqual(self.run_it('add', 'Tea', '5'), (0, ''))
        self.assertEqual(self.run_it('list'), (0, 'Tea  0:05\n'))

    def test_twice(self):
        self.run_it('add', 'Tea', '5')
        self.assertEqual(self.run_it('add', 'Tea', '6')[0], 1)

    def test_tag(self):
        self.run_it('add', 'Tea', '5')
        self.run_it('tag', 'Tea', 'hot')
        self.assertEqual(self.run_it('list', 'hot'), (0, 'Tea  0:05\n'))
        self.assertEqual(self.run_it('list', 'cold'), (0, ''))

    def test_show(self):
        with open('examples/second.json', encoding='utf-8') as f, open(self.path, 'w', encoding='utf-8') as g:
            g.write(f.read())
        self.assertIn('- 3 eggs\n', self.run_it('show', 'Pancakes')[1])

    def test_usage(self):
        self.assertEqual(self.run_it('bake')[0], 2)
