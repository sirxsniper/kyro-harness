import unittest

from meter.tariff import is_night, rates


class TariffTest(unittest.TestCase):
    def test_night_past_midnight(self):
        self.assertEqual([h for h in range(24) if is_night(h, 22, 6)], [0, 1, 2, 3, 4, 5, 22, 23])

    def test_no_night_rate(self):
        self.assertEqual(rates({"day_rate": 30, "night_rate": None}), (30, 30))
