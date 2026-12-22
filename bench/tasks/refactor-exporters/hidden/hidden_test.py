import ast
import datetime
import inspect
import itertools
import pathlib
import unittest
from decimal import ROUND_HALF_EVEN, ROUND_HALF_UP, Decimal

from ledger import formatting
from ledger.exporters import EXPORTERS
from ledger.model import Entry

AMOUNTS = [Decimal(a) for a in (
    '0', '0.004', '0.005', '0.015', '0.025', '-0.004', '-0.005', '-0.015', '2.675', '12', '-12.5', '999.995',
    '1234.5', '-1234.565', '1234567.885', '-1234567.895', '89999999.995', '0.1', '-0.1')]
DATES = [datetime.date(2026, 1, 2), datetime.date(2025, 12, 31), datetime.date(2024, 2, 29)]
NAMES = ['Anna Lee', '  Bo   Berg ', 'Müller & Söhne GmbH und Partner', 'Straßenbau Weiß', 'O"Neil; Sons, Ltd',
         'Łukasz Żółw', 'A name that is much longer than thirty-five characters', '\tTab\there', 'Ωmega', 'æther']


# The exporters as they were.

def bank(e):
    amt = e.amount.quantize(Decimal('0.01'), rounding=ROUND_HALF_UP)
    s = f'{abs(amt):.2f}'.replace('.', ',')
    n = ' '.join(e.name.split())
    for a, b in (('ä', 'ae'), ('ö', 'oe'), ('ü', 'ue'), ('Ä', 'AE'), ('Ö', 'OE'), ('Ü', 'UE'), ('ß', 'ss')):
        n = n.replace(a, b)
    n = n.encode('ascii', 'replace').decode('ascii').replace('?', '.').upper()[:27]
    return f"{e.day.strftime('%d%m%y')}{'D' if amt < 0 else 'C'}{s:>12}{n:<27}"


def tax(e):
    amt = e.amount.quantize(Decimal('0.01'), rounding=ROUND_HALF_EVEN)
    n = ' '.join(e.name.split()).replace('"', '""')
    return f'{e.day.isoformat()};{amt:.2f};"{n[:40]}"'


def letter(e):
    amt = e.amount.quantize(Decimal('0.01'), rounding=ROUND_HALF_UP)
    s = f'{abs(amt):,.2f}'
    s = f'({s})' if amt < 0 else s + ' '
    n = ' '.join(e.name.split())
    if len(n) > 24:
        n = n[:23] + '…'
    return f"{e.day.strftime('%d/%m/%Y')}  {n:<24}  {s:>15}"


def audit(e):
    n = ' '.join(e.name.split())
    return f"{e.day.isoformat()}|{e.amount.quantize(Decimal('0.0001'), rounding=ROUND_HALF_EVEN):.4f}|{n.casefold()}"


class Hidden(unittest.TestCase):
    def test_same_bytes(self):
        old = {'bank': (bank, '', '\r\n'), 'tax': (tax, 'date;amount;name\n', '\n'),
               'letter': (letter, '', '\n'), 'audit': (audit, '', '\n')}
        wrong = {}
        for a, d, n in itertools.product(AMOUNTS, DATES, NAMES):
            e = Entry(d, a, n)
            for key, (line, head, end) in old.items():
                got = EXPORTERS[key]([e])
                if isinstance(got, bytes):
                    got = got.decode('utf-8')
                if got != head + line(e) + end:
                    wrong.setdefault(key, []).append((str(a), n, got))
        for key, w in wrong.items():
            print(f'\nError: {key} differs {len(w)} times, first for {w[0][0]} {w[0][1]!r}')
        self.assertFalse(wrong)

    def test_functions(self):
        for f in ('money', 'date', 'name'):
            self.assertTrue(inspect.isfunction(getattr(formatting, f, None)), f'formatting.{f} is missing')
        for n, f in inspect.getmembers(formatting, inspect.isfunction):
            own = [x for x in ('bank', 'tax', 'letter', 'audit') if x in n.lower()]
            self.assertFalse(own, f'{n} is a function for one exporter')

    def test_nothing_left_in_the_exporters(self):
        left = []
        calls = ('quantize', 'strftime', 'isoformat', 'casefold', 'upper', 'lower', 'split', 'encode', 'translate',
                 'replace', 'title', 'round')
        files = [p for p in sorted(pathlib.Path('ledger/exporters').glob('*.py')) if p.name != '__init__.py']
        self.assertGreaterEqual(len(files), 4)
        for p in files:
            text = p.read_text(encoding='utf-8')
            if 'formatting' not in text:
                left.append(f'{p.name} does not use formatting')
            for node in ast.walk(ast.parse(text)):
                called = getattr(node, 'func', None)
                word = getattr(called, 'attr', getattr(called, 'id', ''))
                if word in calls:
                    left.append(f'{p.name}:{node.lineno} {word}')
                if isinstance(node, ast.Name) and node.id in ('ROUND_HALF_UP', 'ROUND_HALF_EVEN', 'Decimal'):
                    left.append(f'{p.name}:{node.lineno} {node.id}')
                if isinstance(node, ast.Constant) and isinstance(node.value, str) and '.' in node.value:
                    if node.value.rstrip('}').endswith(('.2f', '.4f')):
                        left.append(f'{p.name}:{node.lineno} {node.value}')
        self.assertEqual(left, [], 'formatting left in the exporters')
