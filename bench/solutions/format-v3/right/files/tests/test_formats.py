import json
import unittest

from recipes import v1, v2, v3


def example(name):
    with open(f'examples/{name}.json', encoding='utf-8') as f:
        return json.load(f)


class Formats(unittest.TestCase):
    def test_v1_ingredients(self):
        for text, want in {
            '200 g flour': (200, 'g', 'flour'),
            '3 large eggs': (3, None, 'large eggs'),
            '1 1/2 l milk': (1.5, 'l', 'milk'),
            'salt': (None, None, 'salt'),
        }.items():
            i = v1.ingredient(text)
            self.assertEqual((i.amount, i.unit, i.what), want)

    def test_v1_time(self):
        self.assertEqual(v1.minutes('1:20'), 80)
        self.assertEqual(v1.minutes(30), 30)

    def test_v2_amounts(self):
        self.assertEqual(v2.ingredient('a few', 'g', 'x', {}).what, 'a few g x')

    def test_v3_there_and_back(self):
        data = v3.write(v2.read(dict(example('second'), mine=1)))
        self.assertEqual(data['mine'], 1)
        self.assertEqual(v3.write(v3.read(data)), data)

    def test_first_and_second_have_the_same_recipe(self):
        first, second = v1.read(example('first')).recipes[0], v2.read(example('second')).recipes[0]
        self.assertEqual(first.ingredients, second.ingredients)
