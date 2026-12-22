"""Format 1, see docs/format.md. Only read."""

from .model import Book, Ingredient, Recipe

UNITS = {'g', 'kg', 'ml', 'l', 'tsp', 'tbsp', 'cup'}


def read(data):
    return Book(recipes=[
        Recipe(r['name'], minutes(r['time']), ingredients=[ingredient(i) for i in r['ingredients']])
        for r in data['recipes']
    ])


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
        if len(words) > 1 and words[0] in UNITS:
            unit = words.pop(0)
    return Ingredient(amount, unit, ' '.join(words))
