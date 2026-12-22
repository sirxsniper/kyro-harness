import unittest

from meter.settings.given import from_command_line, from_environment


class GivenTest(unittest.TestCase):
    def test_environment(self):
        got = from_environment({"METER_TAX_PERCENT": "7", "METER_NIGHT_HOURS__FROM": "23", "HOME": "/x"})
        self.assertEqual(got, {"tax_percent": 7, "night_hours": {"from": 23}})

    def test_empty_variable(self):
        self.assertEqual(from_environment({"METER_NOTE": ""}), {})

    def test_command_line(self):
        self.assertEqual(from_command_line(["night_hours.to=5", "note=See you"]), {"night_hours": {"to": 5}, "note": "See you"})
