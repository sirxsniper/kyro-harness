"""Durations such as "1h30m"."""
import re

_PART = re.compile(r"(\d+)([hms])")
_UNIT = {"h": 3600, "m": 3600, "s": 1}


def parse_duration(text):
    """Seconds in a duration such as "1h30m", "45s" or "2h5s". Raises ValueError for anything else."""
    text = text.strip()
    if not re.fullmatch(r"(\d+[hms])+", text):
        raise ValueError(f"not a duration: {text!r}")
    return sum(int(n) * _UNIT[u] for n, u in _PART.findall(text))
