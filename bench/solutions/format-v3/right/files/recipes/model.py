from dataclasses import dataclass, field

from .errors import BookError


@dataclass
class Ingredient:
    amount: int | float | None
    unit: str | None
    what: str
    other: dict = field(default_factory=dict)  # fields of other programs


@dataclass
class Recipe:
    name: str
    minutes: int
    tags: list = field(default_factory=list)
    ingredients: list = field(default_factory=list)
    servings: int | None = None
    other: dict = field(default_factory=dict)

    def add_tag(self, tag):
        if ',' in tag or not tag.strip():
            raise BookError('a tag has no comma and is not empty')
        if tag.strip() not in self.tags:
            self.tags.append(tag.strip())

    def set_servings(self, number):
        if not number.isdecimal() or int(number) == 0:
            raise BookError(f'{number} is not a number of servings')
        self.servings = int(number)


@dataclass
class Book:
    units: str = 'metric'
    recipes: list = field(default_factory=list)
    other: dict = field(default_factory=dict)
    version: int = 3  # of the file it was read from

    def find(self, name):
        for r in self.recipes:
            if r.name == name:
                return r
        raise BookError(f'no recipe {name}')

    def add(self, name, minutes):
        if any(r.name == name for r in self.recipes):
            raise BookError(f'there is a recipe {name} already')
        if not minutes.isdecimal() or int(minutes) == 0:
            raise BookError(f'{minutes} is not a number of minutes')
        self.recipes.append(Recipe(name, int(minutes)))
