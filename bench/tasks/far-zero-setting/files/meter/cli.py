"""The command line."""
import argparse
import os
import sys

from meter.bill import make_bill
from meter.errors import MeterError
from meter.print import as_text
from meter.readings import read
from meter.settings.load import load


def main(argv):
    p = argparse.ArgumentParser(prog="meter")
    sub = p.add_subparsers(dest="command", required=True)
    b = sub.add_parser("bill", help="print a site's bill")
    b.add_argument("site")
    b.add_argument("--set", action="append", default=[], metavar="NAME=VALUE", dest="sets")
    args = p.parse_args(argv)
    try:
        settings = load(args.site, os.environ, args.sets)
        print(as_text(make_bill(settings, read(args.site)), settings))
    except MeterError as e:
        print(f"meter: {e}", file=sys.stderr)
        return 1
    return 0
