FIELDS = {
    'name': str,
    'city': str,
    'country': str,
    'bucket_prefix': str,
    'capacity_gb': int,
    'copy_to': str,
    'retention_days': (int, type(None)),
    'open': bool,
}


def faults(regions):
    """Says what is wrong with the regions, one line for each fault."""
    out = []
    names = [r.get('name') for r in regions]
    if names != sorted(names):
        out.append('index.json is not in alphabetical order')
    for r in regions:
        for field, kind in FIELDS.items():
            if field not in r or not isinstance(r[field], kind):
                out.append(f"{r.get('name')}: {field} is missing or not what it should be")
        out += [f"{r.get('name')}: {k} is not a field" for k in r if k not in FIELDS]
        if r.get('copy_to') not in names:
            out.append(f"{r.get('name')}: copy_to is not a region")
        if r.get('open') and not r.get('retention_days'):
            out.append(f"{r.get('name')}: open, and nobody knows how long to keep deleted files")
    return out
