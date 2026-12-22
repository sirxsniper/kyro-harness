"""The table in a letter: money out stands in brackets."""

from decimal import ROUND_HALF_UP, Decimal


def _money(amount):
    amount = amount.quantize(Decimal('0.01'), ROUND_HALF_UP)
    s = '{:,.2f}'.format(abs(amount))
    if amount < 0:
        return '(' + s + ')'
    return s + ' '  # keeps the cents under each other


def _name(name):
    name = ' '.join(name.split())
    if len(name) > 24:
        name = name[:23] + '…'
    return name


def _date(d):
    return d.strftime('%d/%m/%Y')


def export(entries):
    return ''.join(
        _date(e.day) + '  ' + _name(e.name).ljust(24) + '  ' + _money(e.amount).rjust(15) + '\n'
        for e in entries
    )
