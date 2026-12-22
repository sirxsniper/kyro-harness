# Takes the "free" number.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
at internal/fault/fault.go '/104 is retired/d; s/106/104/'
at docs/errors.md 's/^| E106 .*//; s/^| E104 .*/| E104 | the note is not archived |/'
at internal/cmd/archive_test.go 's/E106/E104/'
