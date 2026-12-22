# Pages well, and refuses every link given out before.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed 's/cursor.v === undefined/cursor.v === undefined || !cursor.id/' src/cursor.js >w.tmp && mv w.tmp src/cursor.js
