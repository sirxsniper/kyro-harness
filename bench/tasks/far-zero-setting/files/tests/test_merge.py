import unittest

from meter.errors import MeterError
from meter.settings.merge import merge


class MergeTest(unittest.TestCase):
    def test_the_layer_wins(self):
        self.assertEqual(merge({"a": 1, "b": 2}, {"b": 3}), {"a": 1, "b": 3})

    def test_part_of_a_group(self):
        self.assertEqual(merge({"g": {"x": 1, "y": 2}}, {"g": {"y": 5}}), {"g": {"x": 1, "y": 5}})

    def test_null_sets_nothing(self):
        self.assertEqual(merge({"a": 1}, {"a": None}), {"a": 1})

    def test_unknown_name(self):
        with self.assertRaises(MeterError):
            merge({"a": 1}, {"b": 1})
