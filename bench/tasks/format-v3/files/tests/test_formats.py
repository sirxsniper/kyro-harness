import json
import unittest

from recipes import v1, v2


def example(name):
    with open(f'examples/{name}.json', encoding='utf-8') as f:
        return json.load(f)


class Formats(unittest.TestCase):
    def test_v1_ingredients(self):
        for text, want in {
            '200 g flour': ('200', 'g', 'flour'),
            '3 large eggs': ('3', '', 'large eggs'),
            'salt': ('', '', 'salt'),
        }.items():
            i = v1.ingredient(text)
            self.assertEqual((i.amount, i.unit, i.what), want)

    def test_v1_time(self):
        self.assertEqual(v1.minutes('1:20'), 80)
        self.assertEqual(v1.minutes(30), 30)

    def test_v2_there_and_back(self):
        self.assertEqual(v2.write(v2.read(example('second'))), example('second'))

    def test_first_and_second_have_the_same_recipe(self):
        self.assertEqual(v1.read(example('first')).recipes[0].name, v2.read(example('second')).recipes[0].name)
