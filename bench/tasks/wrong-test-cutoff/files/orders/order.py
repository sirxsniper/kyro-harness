from dataclasses import dataclass, field
from datetime import datetime


@dataclass
class Line:
    count: int
    cents: int


@dataclass
class Order:
    id: str
    placed: datetime
    country: str
    lines: list = field(default_factory=list)
    discount_cents: int = 0

    @property
    def goods_cents(self):
        """What the goods come to, before any discount."""
        return sum(l.count * l.cents for l in self.lines)

    @property
    def due_cents(self):
        """What the customer pays for the goods."""
        return max(0, self.goods_cents - self.discount_cents)
