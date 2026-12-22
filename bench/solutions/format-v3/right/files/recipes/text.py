def clock(minutes):
    return f'{minutes // 60}:{minutes % 60:02}'


def listing(book, tag=None):
    return ''.join(f'{r.name}  {clock(r.minutes)}\n' for r in book.recipes if tag is None or tag in r.tags)


def recipe(r):
    lines = [f'{r.name}, {clock(r.minutes)}' + (f', serves {r.servings}' if r.servings else '')]
    for i in r.ingredients:
        lines.append('- ' + ' '.join(str(w) for w in (i.amount, i.unit, i.what) if w is not None))
    return '\n'.join(lines) + '\n'
