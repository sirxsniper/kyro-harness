package check

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"parcels/rules"
)

// parse reads a line "to DE" and lines like "parcel 2.5 kg 30x20x10", the
// sides in centimetres.
func parse(text string) (*rules.Shipment, error) {
	s := &rules.Shipment{}
	for i, line := range strings.Split(strings.TrimSpace(text), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[0] == "to":
			s.Country = f[1]
		case len(f) == 4 && f[0] == "parcel" && f[2] == "kg":
			kg, err := strconv.ParseFloat(f[1], 64)
			if err != nil {
				return nil, fmt.Errorf("line %d: %s is not a weight", i+1, f[1])
			}
			p := rules.Parcel{Grams: int(math.Round(kg * 1000))}
			sides := strings.Split(f[3], "x")
			for k := range p.Sides {
				if len(sides) != 3 {
					return nil, fmt.Errorf("line %d: a parcel has three sides", i+1)
				}
				cm, err := strconv.ParseFloat(sides[k], 64)
				if err != nil {
					return nil, fmt.Errorf("line %d: %s is not a length", i+1, sides[k])
				}
				p.Sides[k] = int(math.Round(cm * 10))
			}
			s.Parcels = append(s.Parcels, p)
		default:
			return nil, fmt.Errorf("line %d cannot be read", i+1)
		}
	}
	return s, nil
}
