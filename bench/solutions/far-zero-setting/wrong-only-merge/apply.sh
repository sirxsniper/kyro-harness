# Finds the merge and the rate, and never looks at what is dropped before them.
sed 's/out\[name\] = value or below\[name\]/out[name] = below[name] if value is None else value/' meter/settings/merge.py >w.tmp && mv w.tmp meter/settings/merge.py
sed 's/return day, .*/return day, day if settings["night_rate"] is None else settings["night_rate"]/' meter/tariff.py >w.tmp && mv w.tmp meter/tariff.py
cat >>tests/test_merge.py <<'END'

    def test_zero(self):
        self.assertEqual(merge({"a": 1}, {"a": 0}), {"a": 0})
END
