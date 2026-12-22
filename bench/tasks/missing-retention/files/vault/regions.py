import json
import pathlib


def load(folder):
    """Reads the regions that index.json names, in its order."""
    folder = pathlib.Path(folder)
    names = json.loads((folder / 'index.json').read_text(encoding='utf-8'))
    return [json.loads((folder / f'{n}.json').read_text(encoding='utf-8')) for n in names]
