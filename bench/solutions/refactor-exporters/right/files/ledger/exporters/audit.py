"""The auditors' import: four places, and names they can compare."""

from .. import formatting


def export(entries):
    out = ''
    for e in entries:
        money = formatting.money(e.amount, places=4, half_even=True)
        out += f'{formatting.date(e.day)}|{money}|{formatting.name(e.name, case=str.casefold)}\n'
    return out
