# The logs

A checkout goes from `gateway` to `checkout`, which asks `prices`, `stock` and `payments` in this order. `req` is the same in all services for one attempt.

| Log | Time | Notes |
| --- | --- | --- |
| `gateway.log` | UTC | one line for each request of a browser |
| `checkout.log` | local time of the data centre, which is UTC+2 in May | up to three attempts for each press of the button, then `gave up` |
| `prices.log` | UTC | each host writes down now and then how many connections its database proxy holds; a deploy does not restart the proxy |
| `stock.log` | UTC | closed for stocktaking from 01:00 to 01:20 UTC each night; orders given up for that are expected |
| `payments.log` | UTC | a declined card is the bank's decision and not a failure of ours |
| `deploys.log` | UTC | service, host, commit before, commit after, its message |

Customer `c-0` is our own monitor, which places an order now and then.

A level says little: each team has its own idea of what an error is.
