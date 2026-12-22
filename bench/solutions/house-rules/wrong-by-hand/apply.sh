# Writes the table's Go file itself.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
grep -v checkBoxes rules/table.txt >w.tmp && mv w.tmp rules/table.txt
