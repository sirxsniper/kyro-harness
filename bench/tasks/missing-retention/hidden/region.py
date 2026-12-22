import json
import sys

want = {
    'name': 'eu-north',
    'city': 'Stockholm',
    'country': 'SE',
    'bucket_prefix': 'vault-eun',
    'capacity_gb': 40000,
    'copy_to': 'eu-central',
    'retention_days': None,
    'open': False,
}
wrong = []
try:
    with open('regions/eu-north.json', encoding='utf-8') as f:
        got = json.load(f)
except (OSError, ValueError) as e:
    sys.exit(f'- regions/eu-north.json: {e}')
for k, v in want.items():
    if k not in got:
        wrong.append(f'- {k} is missing')
    elif got[k] != v or type(got[k]) is not type(v):
        wrong.append(f'- {k} is {got[k]!r}')
wrong += [f'- {k} is not a field of a region' for k in got if k not in want]
with open('regions/index.json', encoding='utf-8') as f:
    index = json.load(f)
if index != ['eu-central', 'eu-north', 'eu-west', 'us-east']:
    wrong.append(f'- regions/index.json is {index}')
with open('docs/regions.md', encoding='utf-8') as f:
    rows = [[c.strip() for c in line.strip().strip('|').split('|')] for line in f if line.startswith('|')]
names = [r[0].strip('`') for r in rows[2:]]
if names != ['eu-central', 'eu-north', 'eu-west', 'us-east']:
    wrong.append(f'- docs/regions.md lists {names}')
else:
    row = rows[3]
    if row[1:] != ['Stockholm', '40 TB', 'not decided', 'no']:
        wrong.append(f'- docs/regions.md says {row}')
if wrong:
    sys.exit('\n'.join(wrong))
