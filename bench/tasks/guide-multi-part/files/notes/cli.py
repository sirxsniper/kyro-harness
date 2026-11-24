import argparse
import sys

from notes import store


def main(argv=None):
    p = argparse.ArgumentParser(prog="notes")
    sub = p.add_subparsers(dest="cmd", required=True)
    a = sub.add_parser("add")
    a.add_argument("text")
    sub.add_parser("list")
    args = p.parse_args(argv)
    if args.cmd == "add":
        n = store.add(args.text)
        print(f"note {n} recieved")
    elif args.cmd == "list":
        for item in store.load():
            print(item["text"])
    return 0


if __name__ == "__main__":
    sys.exit(main())
