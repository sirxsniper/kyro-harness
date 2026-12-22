from datetime import timedelta

CUTOFF_HOUR = 14


def is_working_day(day, holidays):
    return not (day.weekday() >= 5 or day in holidays)


def next_working_day(day, holidays):
    day += timedelta(days=1)
    while not is_working_day(day, holidays):
        day += timedelta(days=1)
    return day


def ship_date(when, holidays):
    day = when.date()
    if when.hour >= CUTOFF_HOUR or not is_working_day(day, holidays):
        return next_working_day(day, holidays)
    return day
