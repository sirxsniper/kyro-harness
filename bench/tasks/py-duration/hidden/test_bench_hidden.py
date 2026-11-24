import unittest

from duration import parse_duration


class BenchDuration(unittest.TestCase):
    def test_values(self):
        for text, want in {"1h30m": 5400, "45s": 45, "2m": 120, "1h": 3600, "1h2m3s": 3723, "90m": 5400, " 2h5s ": 7205}.items():
            self.assertEqual(parse_duration(text), want, text)

    def test_errors(self):
        for bad in ["", "1x", "h1", "1.5h", "-1m", "m"]:
            with self.assertRaises(ValueError, msg=bad):
                parse_duration(bad)
