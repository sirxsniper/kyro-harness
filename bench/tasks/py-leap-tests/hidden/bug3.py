"""Calendar helpers."""


def is_leap(year):
    """True for leap years in the Gregorian calendar."""
    return year % 100 != 0 or year % 400 == 0
