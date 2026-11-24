"""Stock keeping for the warehouse: items, quantities, moves and reports."""

MAX_STOCK = 500
LOW_STOCK = 20

_stock = {}
_log = []


def _record(kind, sku, qty):
    _log.append((kind, sku, qty))


def reset():
    _stock.clear()
    _log.clear()


def quantity(sku):
    return _stock.get(sku, 0)


def restock(sku, qty):
    if qty <= 0:
        raise ValueError("restock needs a positive quantity")
    _stock[sku] = quantity(sku) + qty
    _record("restock", sku, qty)
    return _stock[sku]


def take(sku, qty):
    if qty <= 0:
        raise ValueError("take needs a positive quantity")
    have = quantity(sku)
    if qty > have:
        raise ValueError(f"only {have} of {sku} in stock")
    _stock[sku] = have - qty
    _record("take", sku, qty)
    return _stock[sku]


def report_bolts():
    """How many bolts there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("BOL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "bolts", "total": total, "status": status}


def report_nuts():
    """How many nuts there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("NUT-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "nuts", "total": total, "status": status}


def report_washers():
    """How many washers there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("WAS-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "washers", "total": total, "status": status}


def report_screws():
    """How many screws there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("SCR-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "screws", "total": total, "status": status}


def report_hinges():
    """How many hinges there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("HIN-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "hinges", "total": total, "status": status}


def report_brackets():
    """How many brackets there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("BRA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "brackets", "total": total, "status": status}


def report_rails():
    """How many rails there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("RAI-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "rails", "total": total, "status": status}


def report_clamps():
    """How many clamps there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("CLA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "clamps", "total": total, "status": status}


def report_springs():
    """How many springs there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("SPR-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "springs", "total": total, "status": status}


def report_pins():
    """How many pins there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("PIN-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "pins", "total": total, "status": status}


def report_rivets():
    """How many rivets there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("RIV-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "rivets", "total": total, "status": status}


def report_anchors():
    """How many anchors there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("ANC-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "anchors", "total": total, "status": status}


def report_hooks():
    """How many hooks there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("HOO-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "hooks", "total": total, "status": status}


def report_chains():
    """How many chains there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("CHA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "chains", "total": total, "status": status}


def report_cables():
    """How many cables there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("CAB-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "cables", "total": total, "status": status}


def report_pulleys():
    """How many pulleys there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("PUL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "pulleys", "total": total, "status": status}


def report_gears():
    """How many gears there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("GEA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "gears", "total": total, "status": status}


def report_bearings():
    """How many bearings there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("BEA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "bearings", "total": total, "status": status}


def report_seals():
    """How many seals there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("SEA-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "seals", "total": total, "status": status}


def report_valves():
    """How many valves there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("VAL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "valves", "total": total, "status": status}


def report_pipes():
    """How many pipes there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("PIP-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "pipes", "total": total, "status": status}


def report_fittings():
    """How many fittings there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("FIT-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "fittings", "total": total, "status": status}


def report_gaskets():
    """How many gaskets there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("GAS-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "gaskets", "total": total, "status": status}


def report_filters():
    """How many filters there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("FIL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "filters", "total": total, "status": status}


def report_belts():
    """How many belts there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("BEL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "belts", "total": total, "status": status}


def report_fuses():
    """How many fuses there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("FUS-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "fuses", "total": total, "status": status}


def report_relays():
    """How many relays there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("REL-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "relays", "total": total, "status": status}


def report_switches():
    """How many switches there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("SWI-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "switches", "total": total, "status": status}


def report_sockets():
    """How many sockets there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("SOC-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "sockets", "total": total, "status": status}


def report_plugs():
    """How many plugs there are, and whether to order more."""
    total = sum(q for sku, q in _stock.items() if sku.startswith("PLU-"))
    status = "low" if total < LOW_STOCK else "ok"
    return {"group": "plugs", "total": total, "status": status}


def moves(kind=None):
    return [m for m in _log if kind is None or m[0] == kind]


def low_items():
    return sorted(sku for sku, q in _stock.items() if q < LOW_STOCK)
