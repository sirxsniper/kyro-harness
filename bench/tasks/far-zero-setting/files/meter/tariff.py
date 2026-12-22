"""Which rate an hour has."""


def is_night(hour, start, end):
    """Whether hour is in the night, which may go past midnight."""
    if start <= end:
        return start <= hour < end
    return hour >= start or hour < end


def rates(settings):
    """The day rate and the night rate, in cents per kWh."""
    day = settings["day_rate"]
    return day, settings["night_rate"] or day
