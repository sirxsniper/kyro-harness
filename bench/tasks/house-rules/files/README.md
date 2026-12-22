# parcels

Says whether the carrier takes a shipment:

    $ go run . shipment.txt
    refused size 1210

- `check/` reads a shipment and runs the rules over it
- `rules/` holds the rules, one file each, and the table with their order
- `settings/` holds the limits; `parcels.conf` in the current folder can change them
- `cases/` holds shipments and the verdict each must get

| Setting | Default | |
| --- | --- | --- |
| `max_grams` | 31500 | weight of a parcel |
| `max_length` | 1200 | longest side in millimetres |
| `countries` | AT BE DE FR NL | where we send |
