import unittest
from datetime import date, datetime

from orders.dates import ship_date
from orders.order import Line, Order
from orders.shipping import shipping_cents

HOLIDAYS = {date(2026, 12, 25), date(2026, 12, 28)}


def order(*lines, discount=0, country="IE"):
    return Order("A1", datetime(2026, 12, 7, 9), country, [Line(*l) for l in lines], discount)


class Hidden(unittest.TestCase):
    def test_before_the_cutoff(self):
        self.assertEqual(ship_date(datetime(2026, 12, 7, 13, 59, 59), HOLIDAYS), date(2026, 12, 7))

    def test_at_the_cutoff(self):
        self.assertEqual(ship_date(datetime(2026, 12, 7, 14, 0), HOLIDAYS), date(2026, 12, 8))

    def test_friday_after_the_cutoff(self):
        self.assertEqual(ship_date(datetime(2026, 12, 11, 14, 0), HOLIDAYS), date(2026, 12, 14))

    def test_weekend_and_holidays(self):
        self.assertEqual(ship_date(datetime(2026, 12, 12, 8), HOLIDAYS), date(2026, 12, 14))
        self.assertEqual(ship_date(datetime(2026, 12, 24, 15), HOLIDAYS), date(2026, 12, 29))

    def test_free_from_the_limit_before_discount(self):
        self.assertEqual(shipping_cents(order((1, 5000))), 0)
        self.assertEqual(shipping_cents(order((1, 5600), discount=1000)), 0)
        self.assertEqual(shipping_cents(order((1, 4999))), 495)

    def test_abroad(self):
        self.assertEqual(shipping_cents(order((1, 9000), country="FR")), 1450)


if __name__ == "__main__":
    unittest.main()
