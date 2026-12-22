import datetime
from dataclasses import dataclass
from decimal import Decimal


@dataclass(frozen=True)
class Entry:
    """One line of the ledger. Money that came in is positive. Amounts can have
    more than two places: interest and exchange rates are booked as they are."""

    day: datetime.date
    amount: Decimal
    name: str
