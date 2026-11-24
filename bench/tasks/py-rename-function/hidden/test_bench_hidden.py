import unittest

import shop.pricing
from shop.cart import Cart
from shop.checkout import receipt
from shop.pricing import total_price


class BenchRename(unittest.TestCase):
    def test_total_price(self):
        self.assertEqual(total_price([(2.5, 2), (1, 1)]), 6.0)
        self.assertEqual(total_price([(2.5, 2), (1, 1)], 0.1), 5.4)
        self.assertEqual(total_price([]), 0)
        with self.assertRaises(ValueError):
            total_price([(1, 1)], 1)

    def test_users(self):
        c = Cart()
        c.add(2.5, 2)
        c.add(1)
        self.assertEqual(c.total(), 6.0)
        self.assertEqual(c.total(0.5), 3.0)
        self.assertEqual(receipt(c), "Total: £6.00")
        self.assertEqual(receipt(c, 0.25), "Total: £4.50")

    def test_no_alias(self):
        self.assertFalse(hasattr(shop.pricing, "calc"))
