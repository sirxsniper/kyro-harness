// Package rules holds what the carrier asks of a shipment. It also runs in the
// scanner: see KYRO.md before changing it.
package rules

// A Parcel is one parcel of a shipment.
type Parcel struct {
	Grams int
	Sides [3]int // millimetres
}

// A Shipment is what one label is for.
type Shipment struct {
	Country string
	Parcels []Parcel
}

// Limits are the settings the rules go by.
type Limits struct {
	MaxGrams  int
	MaxLength int
	Countries []string
}

// A Fault says why a shipment is refused: a code and the number that is wrong,
// for the scanner's display. The zero Fault is none.
type Fault struct {
	Code   Code
	Number int
}

// A Rule looks at a shipment.
type Rule func(*Shipment, *Limits) Fault

// First returns the first fault that a rule finds, in the order of the table.
func First(s *Shipment, l *Limits) Fault {
	for _, r := range table {
		if f := r(s, l); f != (Fault{}) {
			return f
		}
	}
	return Fault{}
}
