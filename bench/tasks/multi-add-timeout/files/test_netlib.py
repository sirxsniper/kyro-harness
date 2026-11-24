import unittest

from netlib.client import fetch


class NetlibTest(unittest.TestCase):
    def test_retries(self):
        self.assertEqual(fetch("u", retries=5)["retries"], 5)


if __name__ == "__main__":
    unittest.main()
