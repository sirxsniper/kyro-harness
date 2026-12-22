"""The auditors' import: four places, and names they can compare."""

from decimal import Decimal


def export(entries):
    out = ''
    for e in entries:
        amount = e.amount.quantize(Decimal('0.0001'))
        name = ' '.join(e.name.split()).casefold()
        out += '%s|%s|%s\n' % (e.day.isoformat(), format(amount, '.4f'), name)
    return out
