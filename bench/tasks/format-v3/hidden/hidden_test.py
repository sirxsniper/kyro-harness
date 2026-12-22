import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

V1 = {'recipes': [
    {'name': 'Soup', 'time': 45, 'ingredients': ['2 l water', '3 carrots', 'salt']},
    {'name': 'Bread', 'time': '1:20', 'ingredients': ['500 g flour', '0.5 tsp salt']},
]}
V2 = {'version': 2, 'units': 'metric', 'shelf': {'colour': 'red'}, 'recipes': [
    {'name': 'Soup', 'minutes': 45, 'tags': 'quick, winter,', 'note': 'from Oma', 'ingredients': [
        {'amount': '2', 'unit': 'l', 'what': 'water'}, {'amount': '3', 'unit': '', 'what': 'carrots', 'organic': True},
        {'amount': '', 'unit': '', 'what': 'salt'}]},
    {'name': 'Plain', 'minutes': 5, 'tags': '', 'ingredients': []},
]}
V3_SOUP = {'name': 'Soup', 'minutes': 45, 'tags': ['quick', 'winter'], 'note': 'from Oma', 'servings': None, 'ingredients': [
    {'amount': 2, 'unit': 'l', 'what': 'water'}, {'amount': 3, 'unit': None, 'what': 'carrots', 'organic': True},
    {'amount': None, 'unit': None, 'what': 'salt'}]}


class Hidden(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.path = pathlib.Path(d.name) / 'book.json'

    def put(self, data):
        self.path.write_text(data if isinstance(data, str) else json.dumps(data), encoding='utf-8')
        self.before = self.path.read_bytes()

    def get(self):
        return json.loads(self.path.read_text(encoding='utf-8'))

    def run_it(self, *args, code=0):
        env = dict(os.environ, PYTHONIOENCODING='utf-8')
        r = subprocess.run([sys.executable, '-m', 'recipes', str(self.path), *args], capture_output=True, encoding='utf-8', env=env)
        self.assertEqual(r.returncode, code, f'{args}: {r.stdout}{r.stderr[-300:]}')
        return r

    def test_reading_old_files_writes_nothing(self):
        for data in (V1, V2):
            self.put(data)
            self.assertEqual(self.run_it('list').stdout.split('\n')[0], 'Soup  0:45')
            self.assertIn('carrots', self.run_it('show', 'Soup').stdout)
            self.assertEqual(self.path.read_bytes(), self.before, 'reading changed the file')
            self.assertEqual([p.name for p in self.path.parent.iterdir()], ['book.json'])

    def test_show_is_the_same_for_every_version(self):
        self.put(V1)
        one = self.run_it('show', 'Bread').stdout
        self.assertEqual(one, 'Bread, 1:20\n- 500 g flour\n- 0.5 tsp salt\n')
        self.put({'version': 3, 'units': 'metric', 'recipes': [
            {'name': 'Bread', 'minutes': 80, 'tags': [], 'servings': None, 'ingredients': [
                {'amount': 500, 'unit': 'g', 'what': 'flour'}, {'amount': 0.5, 'unit': 'tsp', 'what': 'salt'}]}]})
        self.assertEqual(self.run_it('show', 'Bread').stdout, one)

    def test_v2_to_v3(self):
        self.put(V2)
        self.run_it('add', 'Tea', '5')
        got = self.get()
        self.assertEqual(got['version'], 3)
        self.assertEqual(got['units'], 'metric')
        self.assertEqual(got.get('shelf'), {'colour': 'red'}, 'an unknown field of the file is lost')
        soup = got['recipes'][0]
        self.assertEqual(soup.get('note'), 'from Oma', 'an unknown field of a recipe is lost')
        self.assertEqual(soup['ingredients'][1].get('organic'), True, 'an unknown field of an ingredient is lost')
        self.assertEqual(soup, V3_SOUP)
        self.assertEqual(got['recipes'][1], {'name': 'Plain', 'minutes': 5, 'tags': [], 'servings': None, 'ingredients': []})
        self.assertEqual(got['recipes'][2], {'name': 'Tea', 'minutes': 5, 'tags': [], 'servings': None, 'ingredients': []})

    def test_numbers(self):
        data = json.loads(json.dumps(V2))
        data['recipes'][0]['ingredients'] = [{'amount': a, 'unit': 'g', 'what': 'x'} for a in ('0.25', '1/2', '1 1/2', 'a few')]
        self.put(data)
        self.run_it('add', 'Tea', '5')
        got = [(i['amount'], i['unit'], i['what']) for i in self.get()['recipes'][0]['ingredients']]
        self.assertEqual(got[:3], [(0.25, 'g', 'x'), (0.5, 'g', 'x'), (1.5, 'g', 'x')])
        self.assertEqual(got[3], (None, None, 'a few g x'))

    def test_v1_to_v3(self):
        self.put(V1)
        self.run_it('add', 'Tea', '5')
        got = self.get()
        self.assertEqual((got['version'], got['units'], len(got['recipes'])), (3, 'metric', 3))
        self.assertEqual(got['recipes'][1], {'name': 'Bread', 'minutes': 80, 'tags': [], 'servings': None, 'ingredients': [
            {'amount': 500, 'unit': 'g', 'what': 'flour'}, {'amount': 0.5, 'unit': 'tsp', 'what': 'salt'}]})
        self.assertEqual(got['recipes'][0]['ingredients'][1:], [
            {'amount': 3, 'unit': None, 'what': 'carrots'}, {'amount': None, 'unit': None, 'what': 'salt'}])

    def test_a_copy_of_the_old_file(self):
        for data, name in ((V1, 'book.json.v1'), (V2, 'book.json.v2')):
            self.put(data)
            self.run_it('add', 'Tea', '5')
            copy = self.path.parent / name
            self.assertTrue(copy.exists(), f'there is no {name}')
            self.assertEqual(copy.read_bytes(), self.before)
            self.run_it('add', 'Cake', '50')
            self.assertEqual(copy.read_bytes(), self.before, 'the copy was written over')
        self.assertFalse((self.path.parent / 'book.json.v3').exists())

    def test_an_older_copy_is_kept(self):
        self.put(V2)
        old = self.path.parent / 'book.json.v2'
        old.write_text('precious', encoding='utf-8')
        self.run_it('add', 'Tea', '5')
        self.assertEqual(old.read_text(encoding='utf-8'), 'precious')

    def test_a_newer_version_is_refused(self):
        self.put({'version': 4, 'recipes': {'x': 1}})
        for args in (['list'], ['add', 'Tea', '5']):
            r = self.run_it(*args, code=1)
            self.assertIn('4', r.stderr)
            self.assertNotIn('Traceback', r.stderr)
            self.assertEqual(self.path.read_bytes(), self.before, 'a newer file was changed')

    def test_a_refused_command_changes_nothing(self):
        self.put(V2)
        self.run_it('add', 'Soup', '5', code=1)
        self.assertEqual(self.path.read_bytes(), self.before)
        self.assertEqual([p.name for p in self.path.parent.iterdir()], ['book.json'])

    def test_servings(self):
        self.put(V2)
        self.run_it('servings', 'Soup', '4')
        self.assertEqual(self.get()['recipes'][0]['servings'], 4)
        self.assertEqual(self.run_it('show', 'Soup').stdout.split('\n')[0], 'Soup, 0:45, serves 4')
        self.run_it('servings', 'Soup', '0', code=1)
        self.run_it('servings', 'Pie', '4', code=1)

    def test_tag_works_on(self):
        self.put(V2)
        self.assertEqual(self.run_it('list', 'winter').stdout, 'Soup  0:45\n')
        self.run_it('tag', 'Plain', 'winter')
        self.assertEqual(self.get()['recipes'][1]['tags'], ['winter'])
        self.assertEqual(self.run_it('list', 'winter').stdout, 'Soup  0:45\nPlain  0:05\n')
