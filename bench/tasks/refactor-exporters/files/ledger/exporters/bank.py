"""The bank's format: 45 characters a line, ASCII capitals, CRLF."""

from decimal import ROUND_HALF_UP, Decimal

WIDTH = 27


def _money(amount):
    s = f'{abs(amount):.2f}'
    return s.replace('.', ',')


def _name(name):
    name = ' '.join(name.split())
    for a, b in (('ä', 'ae'), ('ö', 'oe'), ('ü', 'ue'), ('Ä', 'AE'), ('Ö', 'OE'), ('Ü', 'UE'), ('ß', 'ss')):
        name = name.replace(a, b)
    name = name.encode('ascii', 'replace').decode('ascii').replace('?', '.')
    return name.upper()[:WIDTH]


def export(entries):
    out = []
    for e in entries:
        amount = e.amount.quantize(Decimal('0.01'), rounding=ROUND_HALF_UP)
        sign = 'D' if amount < 0 else 'C'
        out.append(f"{e.day.strftime('%d%m%y')}{sign}{_money(amount):>12}{_name(e.name):<{WIDTH}}\r\n")
    return ''.join(out)
