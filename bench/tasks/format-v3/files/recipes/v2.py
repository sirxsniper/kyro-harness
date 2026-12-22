"""Format 2, see docs/format.md."""

from .model import Book, Ingredient, Recipe


def read(data):
    return Book(data['units'], [
        Recipe(r['name'], r['minutes'], r['tags'], [Ingredient(i['amount'], i['unit'], i['what']) for i in r['ingredients']])
        for r in data['recipes']
    ])


def write(book):
    return {
        'version': 2,
        'units': book.units,
        'recipes': [
            {
                'name': r.name,
                'minutes': r.minutes,
                'tags': r.tags,
                'ingredients': [{'amount': i.amount, 'unit': i.unit, 'what': i.what} for i in r.ingredients],
            }
            for r in book.recipes
        ],
    }
