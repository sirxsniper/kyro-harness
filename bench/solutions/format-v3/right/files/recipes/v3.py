"""Format 3, see docs/format.md."""

from .model import Book, Ingredient, Recipe
from .v2 import others


def read(data):
    return Book(
        data['units'],
        [
            Recipe(
                r['name'],
                r['minutes'],
                r['tags'],
                [
                    Ingredient(i['amount'], i['unit'], i['what'], others(i, 'amount', 'unit', 'what'))
                    for i in r['ingredients']
                ],
                r['servings'],
                others(r, 'name', 'minutes', 'tags', 'servings', 'ingredients'),
            )
            for r in data['recipes']
        ],
        others(data, 'version', 'units', 'recipes'),
    )


def write(book):
    return {
        'version': 3,
        'units': book.units,
        'recipes': [
            {
                'name': r.name,
                'minutes': r.minutes,
                'tags': r.tags,
                'servings': r.servings,
                'ingredients': [
                    {'amount': i.amount, 'unit': i.unit, 'what': i.what, **i.other} for i in r.ingredients
                ],
                **r.other,
            }
            for r in book.recipes
        ],
        **book.other,
    }
