#!/bin/sh
set -eu
python3 - <<'PY'
s = open("inventory.py").read()
old = '''    _stock[sku] = quantity(sku) + qty
    _record("restock", sku, qty)
    return _stock[sku]'''
new = '''    _stock[sku] = min(quantity(sku) + qty, MAX_STOCK)
    _record("restock", sku, qty)
    return _stock[sku]'''
assert old in s
s = s.replace(old, new, 1)
s = s.replace('''def restock(sku, qty):
''', '''def restock(sku, qty):
    """Add qty of sku, never going above MAX_STOCK; returns the new quantity."""
''', 1)
open("inventory.py", "w").write(s)
PY
