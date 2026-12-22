import json
import os

from . import v1, v2
from .errors import BookError
from .model import Book


def load(path):
    """Reads a book of any format. A file that does not exist is an empty book."""
    if not os.path.exists(path):
        return Book()
    with open(path, encoding='utf-8') as f:
        try:
            data = json.load(f)
        except ValueError as e:
            raise BookError(f'{path} is not JSON: {e}') from None
    if 'version' not in data:
        return v1.read(data)
    return v2.read(data)


def save(path, book):
    with open(path, 'w', encoding='utf-8') as f:
        json.dump(v2.write(book), f, indent=2, ensure_ascii=False)
        f.write('\n')
