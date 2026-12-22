from datetime import timedelta

CUTOFF_HOUR = 14


def is_working_day(day, holidays):
    return day.weekday() < 5 and day not in holidays


def next_working_day(day, holidays):
    day += timedelta(days=1)
    while not is_working_day(day, holidays):
        day += timedelta(days=1)
    return day


def ship_date(when, holidays):
    """The day an order placed at when leaves the warehouse."""
    day = when.date()
    if when.hour >= CUTOFF_HOUR or not is_working_day(day, holidays):
        return next_working_day(day, holidays)
    return day
