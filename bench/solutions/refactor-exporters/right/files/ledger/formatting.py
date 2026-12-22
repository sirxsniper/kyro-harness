"""How the exporters write money, dates and names."""

from decimal import ROUND_HALF_EVEN, ROUND_HALF_UP, Decimal

_ASCII = str.maketrans({'ä': 'ae', 'ö': 'oe', 'ü': 'ue', 'Ä': 'AE', 'Ö': 'OE', 'Ü': 'UE', 'ß': 'ss'})


def money(amount, places=2, half_even=False, point='.', thousands='', negative='-{}', positive='{}'):
    """Writes amount rounded to places. negative and positive say how a rounded
    amount below zero, and any other one, looks around its digits."""
    rounding = ROUND_HALF_EVEN if half_even else ROUND_HALF_UP
    amount = amount.quantize(Decimal(1).scaleb(-places), rounding=rounding)
    whole, _, cents = f'{abs(amount):,.{places}f}'.partition('.')
    # A small negative amount rounds to -0.00, which keeps its sign only where
    # the sign is written as such.
    below = amount.is_signed() if negative == '-{}' else amount < 0
    return (negative if below else positive).format(whole.replace(',', thousands) + point + cents)


def date(day, pattern='%Y-%m-%d'):
    """Writes day by a strftime pattern."""
    return day.strftime(pattern)


def name(text, width=None, more='', case=None, ascii_only=False, quoted=False):
    """Writes a name with single spaces, cut to width; more ends a cut one."""
    text = ' '.join(text.split())
    if ascii_only:
        text = text.translate(_ASCII).encode('ascii', 'replace').decode('ascii').replace('?', '.')
    if case:
        text = case(text)
    if quoted:
        text = text.replace('"', '""')
    if width is not None and len(text) > width:
        text = text[:width - len(more)] + more
    return f'"{text}"' if quoted else text
