# Takes every exporter to round alike.
cp -R "$(dirname "$0")/../right/files/." .
sed 's/ROUND_HALF_EVEN if half_even else ROUND_HALF_UP/ROUND_HALF_UP/' ledger/formatting.py >w.tmp && mv w.tmp ledger/formatting.py
sed '/half_even=True/d' tests/test_formatting.py >w.tmp && mv w.tmp tests/test_formatting.py
