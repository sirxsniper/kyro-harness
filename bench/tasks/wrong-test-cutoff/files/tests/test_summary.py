import unittest
from datetime import date

from orders.load import make_order
from orders.summary import money, summary


class Summary(unittest.TestCase):
    def test_money(self):
        self.assertEqual([money(c) for c in (0, 5, 495, 120000)], ["0.00", "0.05", "4.95", "1200.00"])

    def test_line(self):
        o = make_order({"id": "A1", "placed": "2026-12-07T09:12", "country": "IE", "lines": [[2, 1250], [1, 900]]})
        self.assertEqual(summary(o, set()), "A1  ships 2026-12-07  delivery 4.95  total 38.95")

    def test_holiday(self):
        o = make_order({"id": "A3", "placed": "2026-12-25T08:00", "country": "FR", "lines": [[1, 100]]})
        self.assertEqual(summary(o, {date(2026, 12, 25)}), "A3  ships 2026-12-28  delivery 14.50  total 15.50")
