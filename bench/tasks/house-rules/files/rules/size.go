package rules

func checkSize(s *Shipment, l *Limits) Fault {
	for _, p := range s.Parcels {
		if longest := max(p.Sides[0], p.Sides[1], p.Sides[2]); longest > l.MaxLength {
			return Fault{Size, longest}
		}
	}
	return Fault{}
}
