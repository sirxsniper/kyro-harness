"""The table in a letter: money out stands in brackets."""

from .. import formatting


def export(entries):
    out = []
    for e in entries:
        # The space keeps the cents under each other.
        money = formatting.money(e.amount, thousands=',', negative='({})', positive='{} ')
        name = formatting.name(e.name, 24, more='…')
        out.append(f"{formatting.date(e.day, '%d/%m/%Y')}  {name:<24}  {money:>15}\n")
    return ''.join(out)
