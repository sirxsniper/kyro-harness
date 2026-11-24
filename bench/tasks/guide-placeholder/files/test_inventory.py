import unittest

import inventory as inv


class InventoryTest(unittest.TestCase):
    def setUp(self):
        inv.reset()

    def test_restock_and_take(self):
        inv.restock("BOL-1", 30)
        self.assertEqual(inv.take("BOL-1", 10), 20)
        self.assertEqual(inv.report_bolts()["total"], 20)

    def test_take_too_many(self):
        inv.restock("NUT-1", 5)
        with self.assertRaises(ValueError):
            inv.take("NUT-1", 6)


if __name__ == "__main__":
    unittest.main()
