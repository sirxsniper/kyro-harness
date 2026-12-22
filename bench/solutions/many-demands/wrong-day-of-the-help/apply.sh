# Everything but one sentence of the README.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed 's/only up to and including this day/only before that day, which is not included itself/' README.md >w.tmp && mv w.tmp README.md
