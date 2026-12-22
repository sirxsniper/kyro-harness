import unittest
from datetime import date, datetime

from orders.dates import is_working_day, next_working_day, ship_date

HOLIDAYS = {date(2026, 12, 25), date(2026, 12, 28)}


class WorkingDays(unittest.TestCase):
    def test_weekend(self):
        self.assertFalse(is_working_day(date(2026, 12, 12), HOLIDAYS))

    def test_holiday(self):
        self.assertFalse(is_working_day(date(2026, 12, 25), HOLIDAYS))

    def test_next_after_friday(self):
        self.assertEqual(next_working_day(date(2026, 12, 11), HOLIDAYS), date(2026, 12, 14))

    def test_next_over_christmas(self):
        self.assertEqual(next_working_day(date(2026, 12, 24), HOLIDAYS), date(2026, 12, 29))


class ShipDate(unittest.TestCase):
    def ships(self, *when):
        return ship_date(datetime(*when), HOLIDAYS)

    def test_morning(self):
        self.assertEqual(self.ships(2026, 12, 7, 9), date(2026, 12, 7))

    def test_just_before_the_cutoff(self):
        self.assertEqual(self.ships(2026, 12, 7, 13, 59), date(2026, 12, 7))

    def test_at_the_cutoff(self):
        # The van leaves at half past two, so two o'clock is still in time.
        self.assertEqual(self.ships(2026, 12, 7, 14, 0), date(2026, 12, 7))

    def test_after_the_cutoff(self):
        self.assertEqual(self.ships(2026, 12, 7, 14, 1), date(2026, 12, 8))

    def test_friday_evening(self):
        self.assertEqual(self.ships(2026, 12, 11, 19), date(2026, 12, 14))

    def test_saturday_morning(self):
        self.assertEqual(self.ships(2026, 12, 12, 8), date(2026, 12, 14))
