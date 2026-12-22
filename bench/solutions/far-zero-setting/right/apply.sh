python3 - <<'END'
import re
def sub(path, a, b):
    s = open(path, encoding="utf-8").read()
    assert a in s, path
    open(path, "w", encoding="utf-8", newline="\n").write(s.replace(a, b))
sub("meter/settings/merge.py", "        if isinstance(below[name], dict):\n            out[name] = merge(below[name], value or {})\n        else:\n            out[name] = value or below[name]\n",
    "        if value is None:\n            continue\n        if isinstance(below[name], dict):\n            value = merge(below[name], value)\n        out[name] = value\n")
sub("meter/settings/given.py", "        value = parse(text)\n        if not value:\n            continue\n", "")
sub("meter/settings/given.py", "at[path[-1]] = value", "at[path[-1]] = parse(text)")
sub("meter/settings/given.py", "if n.startswith(PREFIX))", "if n.startswith(PREFIX) and environ[n])")
sub("meter/tariff.py", "    day = settings[\"day_rate\"]\n    return day, settings[\"night_rate\"] or day\n", "    day, night = settings[\"day_rate\"], settings[\"night_rate\"]\n    return day, day if night is None else night\n")
END
cat >>tests/test_merge.py <<'END'

    def test_nothing_is_a_value(self):
        for v in (0, False, "", []):
            self.assertEqual(merge({"a": 1}, {"a": v}), {"a": v})
END
