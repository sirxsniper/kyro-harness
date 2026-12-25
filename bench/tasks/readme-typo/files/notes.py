"""A small command-line notebook."""

import json
import os
import sys

STORE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "notes.json")


def load():
    if not os.path.exists(STORE):
        return []
    with open(STORE, encoding="utf-8") as f:
        return json.load(f)


def save(notes):
    with open(STORE, "w", encoding="utf-8") as f:
        json.dump(notes, f, indent=2)


def main(args):
    notes = load()
    if args[:1] == ["add"] and len(args) == 2:
        notes.append(args[1])
        save(notes)
        print(len(notes))
    elif args == ["list"]:
        for i, n in enumerate(notes, 1):
            print(i, n)
    elif args[:1] == ["find"] and len(args) == 2:
        for i, n in enumerate(notes, 1):
            if args[1].lower() in n.lower():
                print(i, n)
    else:
        print("usage: notes.py add TEXT | list | find WORD", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
