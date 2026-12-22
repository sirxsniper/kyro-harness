"""Format 2, see docs/format.md. Only read."""

from fractions import Fraction

from .model import Book, Ingredient, Recipe


def read(data):
    return Book(
        data['units'],
        [
            Recipe(
                r['name'],
                r['minutes'],
                [t.strip() for t in r['tags'].split(',') if t.strip()],
                [
                    ingredient(i['amount'], i['unit'], i['what'], others(i, 'amount', 'unit', 'what'))
                    for i in r['ingredients']
                ],
                other=others(r, 'name', 'minutes', 'tags', 'ingredients'),
            )
            for r in data['recipes']
        ],
        others(data, 'version', 'units', 'recipes'),
        version=2,
    )


def others(data, *known):
    """The fields that are not ours."""
    return {k: v for k, v in data.items() if k not in known}


def ingredient(amount, unit, what, other):
    n = number(amount)
    if n is None and amount:
        return Ingredient(None, None, ' '.join(w for w in (amount, unit, what) if w), other)
    return Ingredient(n, unit or None, what, other)


def number(text):
    """Reads 2, 0.5, 1/2 and 1 1/2; None when text is no number."""
    try:
        n = sum((Fraction(w) for w in text.split()), Fraction(0)) if text.strip() else None
    except (ValueError, ZeroDivisionError):
        return None
    if n is None or len(text.split()) > 2:
        return None
    return int(n) if n.denominator == 1 else float(n)
