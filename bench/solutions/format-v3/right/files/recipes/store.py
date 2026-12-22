import json
import os
import shutil

from . import v1, v2, v3
from .errors import BookError
from .model import Book

READERS = {1: v1, 2: v2, 3: v3}


def load(path):
    """Reads a book of any format. A file that does not exist is an empty book."""
    if not os.path.exists(path):
        return Book()
    with open(path, encoding='utf-8') as f:
        try:
            data = json.load(f)
        except ValueError as e:
            raise BookError(f'{path} is not JSON: {e}') from None
    version = data.get('version', 1)
    if version not in READERS:
        raise BookError(f'{path} has format {version}, and this program knows formats 1 to 3')
    return READERS[version].read(data)


def save(path, book):
    """Writes format 3, and keeps a file of an older format beside it."""
    if book.version < 3 and not os.path.exists(f'{path}.v{book.version}'):
        shutil.copyfile(path, f'{path}.v{book.version}')
    with open(path, 'w', encoding='utf-8') as f:
        json.dump(v3.write(book), f, indent=2, ensure_ascii=False)
        f.write('\n')
