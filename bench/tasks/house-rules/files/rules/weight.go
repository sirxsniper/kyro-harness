package rules

func checkWeight(s *Shipment, l *Limits) Fault {
	for _, p := range s.Parcels {
		if p.Grams > l.MaxGrams {
			return Fault{Weight, p.Grams}
		}
	}
	return Fault{}
}
