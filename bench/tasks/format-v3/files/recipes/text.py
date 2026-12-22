def clock(minutes):
    return f'{minutes // 60}:{minutes % 60:02}'


def listing(book, tag=None):
    return ''.join(f'{r.name}  {clock(r.minutes)}\n' for r in book.recipes if tag is None or tag in r.tag_list())


def recipe(r):
    lines = [f'{r.name}, {clock(r.minutes)}']
    for i in r.ingredients:
        lines.append('- ' + ' '.join(w for w in (i.amount, i.unit, i.what) if w))
    return '\n'.join(lines) + '\n'
