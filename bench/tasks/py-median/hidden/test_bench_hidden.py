import unittest

from stats import median


class BenchMedian(unittest.TestCase):
    def test_even(self):
        self.assertEqual(median([1, 2, 3, 4]), 2.5)
        self.assertEqual(median([4, 1, 3, 2]), 2.5)
        self.assertEqual(median([1, 3]), 2.0)
        self.assertEqual(median([10, 20, 30, 40, 50, 60]), 35.0)

    def test_odd_and_empty(self):
        self.assertEqual(median([5]), 5)
        self.assertEqual(median([1, 2, 3]), 2)
        self.assertEqual(median([]), 0.0)

    def test_input_unchanged(self):
        v = [3, 1, 4, 2]
        median(v)
        self.assertEqual(v, [3, 1, 4, 2])
