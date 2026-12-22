"""The tax office's CSV. It rounds halves to the even cent, as the law asks."""

from decimal import ROUND_HALF_EVEN, Decimal


def _money(amount):
    return f"{amount.quantize(Decimal('0.01'), rounding=ROUND_HALF_EVEN):.2f}"


def _name(name):
    name = ' '.join(name.split()).replace('"', '""')
    return f'"{name[:40]}"'


def export(entries):
    lines = ['date;amount;name']
    for e in entries:
        lines.append(';'.join([e.day.isoformat(), _money(e.amount), _name(e.name)]))
    return '\n'.join(lines) + '\n'
