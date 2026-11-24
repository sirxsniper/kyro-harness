import unittest

import inventory as inv


class Hidden(unittest.TestCase):
    def setUp(self):
        inv.reset()

    def test_cap(self):
        self.assertEqual(inv.restock("BOL-1", 300), 300)
        self.assertEqual(inv.restock("BOL-1", 300), 500)
        self.assertEqual(inv.quantity("BOL-1"), 500)
        self.assertEqual(inv.restock("BOL-1", 1), 500)
        with self.assertRaises(ValueError):
            inv.restock("BOL-1", 0)
        self.assertTrue(inv.restock.__doc__ and inv.restock.__doc__.strip())
        self.assertEqual(inv.report_relays()["status"], "low")


if __name__ == "__main__":
    unittest.main()
