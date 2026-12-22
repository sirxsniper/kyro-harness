import datetime
import unittest
from decimal import Decimal

from ledger.exporters import EXPORTERS
from ledger.model import Entry


def entries():
    return [
        Entry(datetime.date(2026, 5, 4), Decimal('1200.50'), 'Anna Lee'),
        Entry(datetime.date(2026, 5, 7), Decimal('-89.99'), 'Bo  Berg'),
    ]


class Exporters(unittest.TestCase):
    def test_bank(self):
        self.assertEqual(
            EXPORTERS['bank'](entries()),
            '040526C     1200,50ANNA LEE                   \r\n'
            '070526D       89,99BO BERG                    \r\n',
        )

    def test_tax(self):
        self.assertEqual(
            EXPORTERS['tax'](entries()),
            'date;amount;name\n2026-05-04;1200.50;"Anna Lee"\n2026-05-07;-89.99;"Bo Berg"\n',
        )

    def test_letter(self):
        self.assertEqual(
            EXPORTERS['letter'](entries()),
            '04/05/2026  Anna Lee                        1,200.50 \n'
            '07/05/2026  Bo Berg                           (89.99)\n',
        )

    def test_audit(self):
        self.assertEqual(
            EXPORTERS['audit'](entries()),
            '2026-05-04|1200.5000|anna lee\n2026-05-07|-89.9900|bo berg\n',
        )
