"""Lays one layer of settings over another."""
from meter.errors import MeterError


def merge(below, layer):
    """The settings of below with those of layer over them."""
    out = dict(below)
    for name, value in layer.items():
        if name not in below:
            raise MeterError(f"no setting named {name}")
        if isinstance(below[name], dict):
            out[name] = merge(below[name], value or {})
        else:
            out[name] = value or below[name]
    return out
