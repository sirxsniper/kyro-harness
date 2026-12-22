package rules

func checkCountry(s *Shipment, l *Limits) Fault {
	for _, c := range l.Countries {
		if c == s.Country {
			return Fault{}
		}
	}
	return Fault{Code: Country}
}
