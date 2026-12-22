import unittest

from vault.check import faults
from vault.regions import load


class Check(unittest.TestCase):
    def test_the_regions(self):
        self.assertEqual(faults(load('regions')), [])

    def test_open_without_retention(self):
        r = dict(load('regions')[0], copy_to='eu-central', retention_days=None)
        self.assertEqual(len(faults([r])), 1)
        self.assertEqual(faults([dict(r, open=False)]), [])
