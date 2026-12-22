import unittest
from decimal import Decimal

from ledger.reader import read


class Reader(unittest.TestCase):
    def test_sample(self):
        got = read('samples/may.csv')
        self.assertEqual([e.amount for e in got], [Decimal('1200.50'), Decimal('-89.995'), Decimal('15')])
