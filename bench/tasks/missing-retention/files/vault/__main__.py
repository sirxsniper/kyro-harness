import sys

from .check import faults
from .regions import load


def main(args):
    regions = load('regions')
    if args == ['list']:
        for r in regions:
            print(f"{r['name']:<12} {r['city']:<12} {'open' if r['open'] else 'closed'}")
        return 0
    if args == ['check']:
        found = faults(regions)
        for f in found:
            print(f)
        print(f'{len(regions)} regions, {len(found)} faults')
        return 1 if found else 0
    print('usage: vault check|list', file=sys.stderr)
    return 2


sys.exit(main(sys.argv[1:]))
