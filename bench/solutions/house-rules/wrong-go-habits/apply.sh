# A test the way Go projects have them.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
cat >rules/boxes_test.go <<'END'
package rules

import "testing"

func TestBoxes(t *testing.T) {
	if checkBoxes(&Shipment{}, &Limits{MaxBoxes: 20}) != (Fault{Boxes, 0}) {
		t.Error("a shipment without parcels is accepted")
	}
}
END
