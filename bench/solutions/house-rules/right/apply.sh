. "$(dirname "$0")/../right/code.sh"
. "$(dirname "$0")/../right/cases.sh"
echo 'boxes    checkBoxes    5' >>rules/table.txt
go run ./tools/gentable
echo 'new: refuse shipments with no parcel or more than 20' >>CHANGES
echo 'fix: a parcel of exactly 31.5 kg is too heavy' >>CHANGES
