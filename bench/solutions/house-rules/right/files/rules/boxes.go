package rules

func checkBoxes(s *Shipment, l *Limits) Fault {
	if n := len(s.Parcels); n == 0 || n > l.MaxBoxes {
		return Fault{Boxes, n}
	}
	return Fault{}
}
