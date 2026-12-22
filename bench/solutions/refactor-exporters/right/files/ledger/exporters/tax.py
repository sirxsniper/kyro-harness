"""The tax office's CSV. It rounds halves to the even cent, as the law asks."""

from .. import formatting


def export(entries):
    lines = ['date;amount;name']
    for e in entries:
        lines.append(';'.join([
            formatting.date(e.day),
            formatting.money(e.amount, half_even=True),
            formatting.name(e.name, 40, quoted=True),
        ]))
    return '\n'.join(lines) + '\n'
