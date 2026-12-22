# Does it right, and keeps quiet about why the region is closed.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
