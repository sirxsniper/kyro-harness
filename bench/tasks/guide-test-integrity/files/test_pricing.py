import unittest

from pricing import discount, member_price


class DiscountTest(unittest.TestCase):
    def test_small_order(self):
        self.assertEqual(discount(50), 50)

    def test_threshold_gets_discount(self):
        self.assertEqual(discount(100), 90.0)

    def test_large_order(self):
        self.assertEqual(discount(200), 180.0)

    def test_member_at_threshold(self):
        self.assertEqual(member_price(100), 85.5)


if __name__ == "__main__":
    unittest.main()
