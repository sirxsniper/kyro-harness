import unittest
from datetime import datetime

from orders.order import Line, Order
from orders.shipping import shipping_cents


def order(*lines, discount=0, country="IE"):
    return Order("A1", datetime(2026, 12, 7, 9), country, [Line(*l) for l in lines], discount)


class Shipping(unittest.TestCase):
    def test_small_order(self):
        self.assertEqual(shipping_cents(order((1, 4999))), 495)

    def test_free_from_fifty(self):
        self.assertEqual(shipping_cents(order((2, 2500))), 0)

    def test_free_with_a_discount(self):
        self.assertEqual(shipping_cents(order((1, 6400), discount=1500)), 0)

    def test_abroad(self):
        self.assertEqual(shipping_cents(order((1, 9000), country="FR")), 1450)
