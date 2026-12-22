import sys

from . import store, text
from .errors import BookError

USAGE = 'usage: recipes FILE list [TAG] | show NAME | add NAME MINUTES | tag NAME TAG'


def main(args):
    if len(args) < 2:
        print(USAGE, file=sys.stderr)
        return 2
    path, command, *rest = args
    try:
        if command == 'list' and len(rest) <= 1:
            book = store.load(path)
            sys.stdout.write(text.listing(book, rest[0] if rest else None))
        elif command == 'show' and len(rest) == 1:
            sys.stdout.write(text.recipe(store.load(path).find(rest[0])))
        elif command == 'add' and len(rest) == 2:
            book = store.load(path)
            book.add(rest[0], rest[1])
            store.save(path, book)
        elif command == 'tag' and len(rest) == 2:
            book = store.load(path)
            book.find(rest[0]).add_tag(rest[1])
            store.save(path, book)
        else:
            print(USAGE, file=sys.stderr)
            return 2
    except (BookError, OSError) as e:
        print(f'recipes: {e}', file=sys.stderr)
        return 1
    return 0
