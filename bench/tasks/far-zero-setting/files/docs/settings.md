# Settings

A bill uses the settings of four layers. A higher one wins:

1. `config/defaults.json`: every setting there is, with its default.
2. `config/sites/<site>.json`: what is different for the site.
3. Environment variables: `METER_TAX_PERCENT=7`. A part of a group has two underscores: `METER_NIGHT_HOURS__FROM=23`. An empty variable counts as not set.
4. The command line: `--set tax_percent=7`, `--set night_hours.from=23`. `--set note=` empties a text.

Rules:

- What a layer sets counts, whatever the value: `0`, `false`, an empty text and an empty list are values like any other.
- `null` sets nothing: the layer below decides.
- A layer may set a part of a group; the other parts come from below.
- A name that is not in the defaults is an error.

| Setting | Meaning |
| --- | --- |
| `name` | the name on the bill |
| `currency` | shown after the total |
| `day_rate`, `night_rate` | cents per kWh; a night rate of `null` in the end means the day rate, `0` means free |
| `night_hours` | a group: `from` and `to`, hours from 0 to 23 |
| `standing_charge` | cents per bill |
| `credits` | a list of `text` and `cents` to take off |
| `tax_percent` | added at the end |
| `show_readings` | whether the bill says how many readings there were |
| `note` | the last line of the bill, left out when empty |
