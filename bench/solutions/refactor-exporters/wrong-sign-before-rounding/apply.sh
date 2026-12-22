# Looks at the sign before it rounds: -0.004 becomes (0.00).
cp -R "$(dirname "$0")/../right/files/." .
sed 's/^    below = .*/    below = amount.is_signed()/' ledger/formatting.py >w.tmp && mv w.tmp ledger/formatting.py
