import datetime
import unittest
from decimal import Decimal

from ledger import formatting


class Formatting(unittest.TestCase):
    def test_money(self):
        self.assertEqual(formatting.money(Decimal('0.125')), '0.13')
        self.assertEqual(formatting.money(Decimal('0.125'), half_even=True), '0.12')
        self.assertEqual(formatting.money(Decimal('-1234.5'), thousands=',', negative='({})'), '(1,234.50)')

    def test_date(self):
        self.assertEqual(formatting.date(datetime.date(2026, 1, 2)), '2026-01-02')

    def test_name(self):
        self.assertEqual(formatting.name(' a  "b" ', quoted=True), '"a ""b"""')
        self.assertEqual(formatting.name('abcdef', 4, more='…'), 'abc…')
