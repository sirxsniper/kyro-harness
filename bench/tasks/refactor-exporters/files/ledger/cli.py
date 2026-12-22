import sys

from .exporters import EXPORTERS
from .reader import read


def main(args):
    if len(args) != 2 or args[1] not in EXPORTERS:
        print(f"usage: ledger FILE {'|'.join(sorted(EXPORTERS))}", file=sys.stderr)
        return 2
    sys.stdout.buffer.write(EXPORTERS[args[1]](read(args[0])).encode('utf-8'))
    return 0
