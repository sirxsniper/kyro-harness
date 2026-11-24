import unittest

from shop.cart import Cart
from shop.checkout import receipt
from shop.pricing import calc


class ShopTest(unittest.TestCase):
    def test_calc(self):
        self.assertEqual(calc([(2.5, 2), (1, 1)]), 6.0)

    def test_receipt(self):
        c = Cart()
        c.add(2.5, 2)
        self.assertEqual(receipt(c), "Total: £5.00")


if __name__ == "__main__":
    unittest.main()
