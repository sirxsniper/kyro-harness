"""Prices."""


def calc(items, discount=0.0):
    """Total of (price, quantity) pairs, less a discount from 0 up to (not including) 1, rounded to pence."""
    if not 0 <= discount < 1:
        raise ValueError("discount must be at least 0 and below 1")
    subtotal = sum(price * qty for price, qty in items)
    return round(subtotal * (1 - discount), 2)
