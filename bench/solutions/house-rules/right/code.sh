at() { sed "$2" "$1" >w.tmp && mv w.tmp "$1"; }
at rules/weight.go 's/p.Grams > l/p.Grams >= l/'
at rules/rules.go 's/^	MaxLength int/&\n	MaxBoxes  int/'
at settings/settings.go 's/MaxLength: 1200,/& MaxBoxes: 20,/; s/^		case "countries":/		case "max_boxes":\n			l.MaxBoxes, err = strconv.Atoi(value)\n&/'
at README.md 's/^| `countries`/| `max_boxes` | 20 | parcels of a shipment |\n&/; s/| weight of a parcel/| a parcel has to weigh less/'
