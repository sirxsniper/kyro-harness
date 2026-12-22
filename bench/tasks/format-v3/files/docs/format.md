# The file

## Format 1

    {"recipes": [{"name": "Bread", "time": "1:20", "ingredients": ["500 g flour", "3 eggs", "salt"]}]}

There is no `version`. `time` is minutes as a number, or hours and minutes as text. An ingredient is one text: an amount, a unit and a name, or an amount and a name, or only a name. The units are `g`, `kg`, `ml`, `l`, `tsp`, `tbsp` and `cup`; any other word belongs to the name.

## Format 2

    {"version": 2, "units": "metric", "recipes": [
      {"name": "Bread", "minutes": 80, "tags": "baking, quick", "ingredients": [
        {"amount": "500", "unit": "g", "what": "flour"},
        {"amount": "3", "unit": "", "what": "eggs"},
        {"amount": "", "unit": "", "what": "salt"}]}]}

`tags` is a text with commas. `amount` is a text. An empty text is "none".

## Format 3

    {"version": 3, "units": "metric", "recipes": [
      {"name": "Bread", "minutes": 80, "tags": ["baking", "quick"], "servings": null, "ingredients": [
        {"amount": 500, "unit": "g", "what": "flour"},
        {"amount": 3, "unit": null, "what": "eggs"},
        {"amount": null, "unit": null, "what": "salt"}]}]}

- `tags` is a list, without empty ones.
- `amount` is a number: `1/2` becomes `0.5` and `1 1/2` becomes `1.5`; a whole number stays one, without `.0`. An amount that is no number (`a few`) goes in front of the name with its unit, and `amount` and `unit` are `null`: `{"amount": null, "unit": null, "what": "a few g x"}`.
- "None" is `null`, no longer an empty text.
- `servings` is new: a whole number from 1, or `null`. `recipes FILE servings NAME NUMBER` sets it, and `show` writes `, serves 4` after the time when there is one.

## Files of every version

1. Files of formats 1, 2 and 3 can be read. Each command prints the same for the same recipe, whatever the format.
2. Format 3 is the only one we write. A command that only reads (`list`, `show`) never writes, and neither does one that fails.
3. The first time a file of format 1 or 2 is written as format 3, the old file is kept beside it, byte for byte, as `book.json.v1` or `book.json.v2`. If there is a file of that name already, it stays as it is.
4. Other programs put fields of their own into the file, the recipes and the ingredients. They stay.
5. A file of a later format than 3 is refused with a message that names its version and exit code 1, and is not touched.
