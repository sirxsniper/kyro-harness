import csv
import datetime
from decimal import Decimal

from .model import Entry


def read(path):
    """Reads the entries of a CSV file with the columns date, amount and name."""
    with open(path, encoding='utf-8', newline='') as f:
        return [
            Entry(datetime.date.fromisoformat(row['date']), Decimal(row['amount']), row['name'])
            for row in csv.DictReader(f)
        ]
