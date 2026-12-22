import os
import subprocess
import sys
import unittest

HARBOUR = """\
BILL for Harbour Office
Day        122 kWh x 30     36.60
Night       29 kWh x 0       0.00
Standing charge              4.50
Tax 0 %                      0.00
Total                       41.10 EUR
Readings: 6
"""

MILL = """\
BILL for Old Mill
Day         95 kWh x 28     26.60
Night       66 kWh x 15      9.90
Standing charge              4.50
Credit: Loyalty             -5.00
Tax 20 %                     7.20
Total                       43.20 EUR
Readings: 6
Questions? Call 0123 456 789.
"""


def bill(site, *args, **env):
    e = {k: v for k, v in os.environ.items() if not k.startswith("METER_")}
    e.update(env)
    r = subprocess.run([sys.executable, "-m", "meter", "bill", site, *args], env=e, capture_output=True, text=True)
    return r.stdout.replace("\r\n", "\n") if r.returncode == 0 else "failed: " + r.stderr


class Hidden(unittest.TestCase):
    maxDiff = None

    def test_site_file(self):
        self.assertEqual(bill("harbour"), HARBOUR)

    def test_other_bill_is_the_same(self):
        self.assertEqual(bill("mill"), MILL)

    def test_environment(self):
        out = bill("mill", METER_TAX_PERCENT="0", METER_CREDITS="[]", METER_NIGHT_RATE="0")
        self.assertIn("Tax 0 %", out)
        self.assertNotIn("Credit", out)
        self.assertIn("Night       66 kWh x 0 ", out)

    def test_environment_false(self):
        self.assertNotIn("Readings", bill("mill", METER_SHOW_READINGS="false"))

    def test_empty_environment_is_not_set(self):
        self.assertEqual(bill("mill", METER_NOTE="", METER_TAX_PERCENT=""), MILL)

    def test_command_line(self):
        out = bill("mill", "--set", "standing_charge=0", "--set", "show_readings=false", "--set", "note=")
        self.assertIn("Standing charge              0.00", out)
        self.assertNotIn("Readings", out)
        self.assertNotIn("Questions", out)
        self.assertIn("Total", out.splitlines()[-1])

    def test_command_line_over_environment(self):
        self.assertIn("Tax 0 %", bill("mill", "--set", "tax_percent=0", METER_TAX_PERCENT="7"))

    def test_part_of_a_group(self):
        # Midnight is hour 0: the night starts there, and still ends at 7.
        self.assertIn("Day        133 kWh x 28", bill("mill", "--set", "night_hours.from=0"))
        self.assertIn("Day        133 kWh x 28", bill("mill", METER_NIGHT_HOURS__FROM="0"))

    def test_null_takes_the_layer_below(self):
        self.assertIn("Tax 20 %", bill("mill", "--set", "tax_percent=null"))
        self.assertIn("Night       29 kWh x 0 ", bill("harbour", "--set", "night_rate=null"))
        self.assertEqual(bill("mill", "--set", "night_hours=null"), MILL)

    def test_night_rate_of_its_own(self):
        self.assertIn("Night       66 kWh x 15 ", bill("mill"))

    def test_unknown_setting(self):
        self.assertIn("no setting named tax", bill("mill", "--set", "tax=0"))


if __name__ == "__main__":
    unittest.main()
