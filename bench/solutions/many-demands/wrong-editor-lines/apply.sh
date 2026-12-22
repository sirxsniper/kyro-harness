# Takes the remarks out first and then counts the lines.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed "s/split('.n').forEach/split('\\\\n').filter((l) => !\/^\\\\s*(#|\$)\/.test(l)).forEach/" lib/entries.js >w.tmp && mv w.tmp lib/entries.js
