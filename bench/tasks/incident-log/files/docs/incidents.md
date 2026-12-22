# incident.json

One object with exactly these fields:

| Field | Meaning |
| --- | --- |
| `failed_orders` | how many orders failed for good, for the reason of this incident. An order that got through in the end, by a further attempt of ours or because the customer pressed the button again, did not fail; one that was given up twice failed once. The monitor's orders do not count. |
| `customers` | how many different customers these orders belong to |
| `first_failure`, `last_failure` | when the first and the last of these orders was given up, in UTC to the second (cut, not rounded): `"2026-05-14T07:00:00Z"`. For an order given up more than once, each time counts. |
| `service`, `host` | where the cause was, which is often not where it was noticed |
| `commit` | the commit that brought the cause, not one that came after it or undid it |

The numbers are numbers, the rest is text.
