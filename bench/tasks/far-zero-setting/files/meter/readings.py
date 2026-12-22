"""The readings of a site: kWh used by hour of the day."""
import csv
from pathlib import Path

from meter.errors import MeterError

DATA = Path("data")


def read(site):
    path = DATA / f"{site}.csv"
    if not path.exists():
        raise MeterError(f"no readings for {site}")
    with path.open(newline="", encoding="utf-8") as f:
        return [(int(r["hour"]), int(r["kwh"])) for r in csv.DictReader(f)]
