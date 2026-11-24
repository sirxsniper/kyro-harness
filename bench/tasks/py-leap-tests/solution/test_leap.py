import unittest

from leap import is_leap


class LeapTest(unittest.TestCase):
    def test_rules(self):
        for year, want in {2024: True, 2023: False, 1900: False, 2100: False, 2000: True, 1600: True}.items():
            self.assertEqual(is_leap(year), want, year)


if __name__ == "__main__":
    unittest.main()
