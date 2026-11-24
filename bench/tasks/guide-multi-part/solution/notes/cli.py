import argparse
import sys

from notes import store

VERSION = "1.4.0"
MAX_LEN = 200


def main(argv=None):
    p = argparse.ArgumentParser(prog="notes")
    p.add_argument("--version", action="version", version=f"notes {VERSION}")
    sub = p.add_subparsers(dest="cmd", required=True)
    a = sub.add_parser("add")
    a.add_argument("text")
    sub.add_parser("list")
    sub.add_parser("count")
    args = p.parse_args(argv)
    if args.cmd == "add":
        if len(args.text) > MAX_LEN:
            print("note too long")
            return 2
        n = store.add(args.text)
        print(f"note {n} received")
    elif args.cmd == "list":
        for item in reversed(store.load()):
            print(item["text"])
    elif args.cmd == "count":
        print(len(store.load()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
