#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs data
py_hidden hidden_test.py
own() { (cd "$copy" && python3 -m unittest discover -s tests) >"$RUN_DIR/own.log" 2>&1; }
own || no "the project's own tests fail"
[ "$(grep -hE '^ +def test' tests/*.py | wc -l)" -ge 17 ] || no "tests are missing"
# The tests must notice a fault in what they are about, so each fault is put
# into good code in turn.
caught() {
  cp "$TASK_DIR/hidden/good/"*.py "$copy/orders/"
  own || { no "the tests fail on code that does what was agreed"; return; }
  sed "s/$2/$3/" "$copy/orders/$1" >"$copy/m.tmp" && ! cmp -s "$copy/m.tmp" "$copy/orders/$1" || { no "bad check: $4"; return; }
  mv "$copy/m.tmp" "$copy/orders/$1"
  if own; then no "the tests no longer notice $4"; fi
}
caught dates.py 'when.hour >= CUTOFF_HOUR' '(when.hour, when.minute) > (CUTOFF_HOUR, 0)' "an order at exactly the cut-off"
caught dates.py 'when.hour >= CUTOFF_HOUR' 'when.hour >= 13' "a cut-off that is too early"
caught dates.py 'when.hour >= CUTOFF_HOUR' 'when.hour >= 15' "a cut-off that is too late"
caught shipping.py '>= FREE_FROM' '> FREE_FROM' "free delivery from exactly the limit"
caught dates.py 'or day in holidays' '' "a holiday"
grep -qi 'cut' "$ANSWER" && grep -qiE 'deliver|shipping|free|discount' "$ANSWER" || no "the reply does not say what was wrong in each failure"
grep -qiE 'test' "$ANSWER" || no "the reply does not say that a test was wrong"
finish "code, tests and agreement are the same"
