"""Works out a bill. Amounts are in cents."""
from dataclasses import dataclass, field

from meter.tariff import is_night, rates


@dataclass
class Bill:
    name: str
    day_kwh: int = 0
    night_kwh: int = 0
    day_rate: int = 0
    night_rate: int = 0
    standing: int = 0
    credits: list = field(default_factory=list)
    tax_percent: int = 0
    readings: int = 0

    @property
    def net(self):
        used = self.day_kwh * self.day_rate + self.night_kwh * self.night_rate
        return used + self.standing - sum(c["cents"] for c in self.credits)

    @property
    def tax(self):
        return round(self.net * self.tax_percent / 100)

    @property
    def total(self):
        return self.net + self.tax


def make_bill(settings, readings):
    hours = settings["night_hours"]
    night = sum(k for h, k in readings if is_night(h, hours["from"], hours["to"]))
    day_rate, night_rate = rates(settings)
    return Bill(
        name=settings["name"],
        day_kwh=sum(k for _, k in readings) - night,
        night_kwh=night,
        day_rate=day_rate,
        night_rate=night_rate,
        standing=settings["standing_charge"],
        credits=settings["credits"],
        tax_percent=settings["tax_percent"],
        readings=len(readings),
    )
