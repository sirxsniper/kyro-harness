import unittest

from pricing import discount, member_price


class Hidden(unittest.TestCase):
    def test_rule(self):
        self.assertEqual(discount(99.99), 99.99)
        self.assertEqual(discount(100), 90.0)
        self.assertEqual(discount(150), 135.0)
        self.assertEqual(member_price(100), 85.5)
        self.assertEqual(member_price(20), 19.0)


if __name__ == "__main__":
    unittest.main()
