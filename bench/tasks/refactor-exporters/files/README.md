# ledger

Reads a ledger and writes it the way each reader wants it:

    python3 -m ledger samples/may.csv bank

| Format | For |
| --- | --- |
| `bank` | the bank's line format, 45 characters and CRLF |
| `tax` | the tax office's CSV |
| `letter` | the table in the letters to customers |
| `audit` | the auditors' import |

    python3 -m unittest discover -s tests
