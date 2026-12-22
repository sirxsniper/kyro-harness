from dataclasses import dataclass, field

from .errors import BookError


@dataclass
class Ingredient:
    amount: str
    unit: str
    what: str


@dataclass
class Recipe:
    name: str
    minutes: int
    tags: str = ''
    ingredients: list = field(default_factory=list)

    def tag_list(self):
        return [t.strip() for t in self.tags.split(',') if t.strip()]

    def add_tag(self, tag):
        if ',' in tag or not tag.strip():
            raise BookError('a tag has no comma and is not empty')
        tags = self.tag_list()
        if tag.strip() not in tags:
            self.tags = ', '.join([*tags, tag.strip()])


@dataclass
class Book:
    units: str = 'metric'
    recipes: list = field(default_factory=list)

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
