"""Format 1, see docs/format.md. Only read."""

from . import v2
from .model import Book, Recipe

UNITS = {'g', 'kg', 'ml', 'l', 'tsp', 'tbsp', 'cup'}


def read(data):
    return Book(
        recipes=[
            Recipe(
                r['name'],
                minutes(r['time']),
                ingredients=[ingredient(i) for i in r['ingredients']],
                other=v2.others(r, 'name', 'time', 'ingredients'),
            )
            for r in data['recipes']
        ],
        other=v2.others(data, 'recipes'),
        version=1,
    )


def minutes(time):
    if isinstance(time, str):
        h, m = time.split(':')
        return int(h) * 60 + int(m)
    return time


def ingredient(text):
    words = text.split()
    amount = unit = ''
    if len(words) > 1 and words[0][0].isdigit():
        amount = words.pop(0)
        if len(words) > 1 and v2.number(amount + ' ' + words[0]) is not None:
            amount += ' ' + words.pop(0)
        if len(words) > 1 and words[0] in UNITS:
            unit = words.pop(0)
    return v2.ingredient(amount, unit, ' '.join(words), {})
