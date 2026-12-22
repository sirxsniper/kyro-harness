# Keeps the fields of the file and the recipes, and forgets the ingredients.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed "s/, \*\*i.other}/}/" recipes/v3.py >w.tmp && mv w.tmp recipes/v3.py
