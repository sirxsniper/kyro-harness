// Package check reads a shipment and says whether the carrier takes it.
package check

import (
	"fmt"

	"parcels/rules"
)

// Text returns the verdict on a shipment: "accepted", or "refused" with the
// rule and its number.
func Text(text string, l rules.Limits) string {
	s, err := parse(text)
	if err != nil {
		return "unreadable: " + err.Error()
	}
	if f := rules.First(s, &l); f != (rules.Fault{}) {
		return fmt.Sprintf("refused %s %d", f.Code, f.Number)
	}
	return "accepted"
}
