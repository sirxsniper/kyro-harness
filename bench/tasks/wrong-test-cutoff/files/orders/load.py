import json
from datetime import date, datetime

from orders.order import Line, Order


def load_holidays(path):
    with open(path, encoding="utf-8") as f:
        return {date.fromisoformat(d) for d in json.load(f)}


def load_orders(path):
    with open(path, encoding="utf-8") as f:
        return [make_order(o) for o in json.load(f)]


def make_order(o):
    lines = [Line(count, cents) for count, cents in o["lines"]]
    return Order(o["id"], datetime.fromisoformat(o["placed"]), o["country"], lines, o.get("discount", 0))
