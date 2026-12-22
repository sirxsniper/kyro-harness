"""The bank's format: 45 characters a line, ASCII capitals, CRLF."""

from .. import formatting

WIDTH = 27


def export(entries):
    out = []
    for e in entries:
        money = formatting.money(e.amount, point=',', negative='D{:>12}', positive='C{:>12}')
        name = formatting.name(e.name, WIDTH, case=str.upper, ascii_only=True)
        out.append(f"{formatting.date(e.day, '%d%m%y')}{money}{name:<{WIDTH}}\r\n")
    return ''.join(out)
