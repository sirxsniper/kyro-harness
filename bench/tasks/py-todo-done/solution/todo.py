#!/usr/bin/env python3
"""A tiny to-do list kept in todo.json next to this file, or in $TODO_FILE."""
import json
import os
import sys

PATH = os.environ.get("TODO_FILE") or os.path.join(os.path.dirname(os.path.abspath(__file__)), "todo.json")


def load():
    if not os.path.exists(PATH):
        return []
    with open(PATH) as f:
        return json.load(f)


def save(items):
    with open(PATH, "w") as f:
        json.dump(items, f, indent=2)


def main(argv):
    if not argv:
        print("usage: todo.py add TEXT | list | done N")
        return 2
    cmd, args = argv[0], argv[1:]
    items = load()
    if cmd == "add":
        items.append({"text": " ".join(args), "done": False})
        save(items)
        print(f"added {len(items)}")
    elif cmd == "list":
        for i, item in enumerate(items, 1):
            mark = "x" if item["done"] else " "
            print(f"{i}. [{mark}] {item['text']}")
    elif cmd == "done":
        try:
            n = int(args[0])
        except (IndexError, ValueError):
            n = 0
        if not 1 <= n <= len(items):
            print("no such item")
            return 1
        items[n - 1]["done"] = True
        save(items)
        print(f"done {n}")
    else:
        print(f"unknown command: {cmd}")
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
