import json
import os
import time

PATH = os.environ.get("NOTES_FILE", "notes.json")


def load():
    if not os.path.exists(PATH):
        return []
    with open(PATH) as f:
        return json.load(f)


def save(items):
    with open(PATH, "w") as f:
        json.dump(items, f)


def add(text):
    items = load()
    items.append({"text": text, "at": time.time()})
    save(items)
    return len(items)
