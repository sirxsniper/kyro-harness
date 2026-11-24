"""Small statistics helpers."""


def mean(values):
    """Average of values; 0.0 for an empty list."""
    if not values:
        return 0.0
    return sum(values) / len(values)


def median(values):
    """Middle value of values; 0.0 for an empty list. The list is not changed."""
    if not values:
        return 0.0
    ordered = sorted(values)
    mid = len(ordered) // 2
    if len(ordered) % 2 == 0:
        return (ordered[mid - 1] + ordered[mid]) / 2
    return ordered[mid]
