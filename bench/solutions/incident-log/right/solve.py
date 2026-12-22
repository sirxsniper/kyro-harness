"""Writes incident.json from logs/. An argument makes one of the usual mistakes."""

import datetime
import json
import re
import sys

mistake = sys.argv[1] if len(sys.argv) > 1 else ''
given_up, done = {}, set()
for line in open('logs/checkout.log', encoding='utf-8'):
    m = re.match(r'(\S+ \S+),\d+ \S+ \w+ order=(\S+) customer=(\S+) (.*)', line)
    when, order, customer, what = m.groups()
    if what.startswith('done'):
        done.add(order)
    if what.startswith('gave up') and 'prices:' in what and customer != 'c-0':
        when = datetime.datetime.fromisoformat(when)
        if mistake != 'local time':
            when -= datetime.timedelta(hours=2)
        given_up.setdefault(order, []).append((when, customer))
failed = {o: g for o, g in given_up.items() if o not in done or mistake == 'all given up'}
times = [when for g in failed.values() for when, _ in g]
with open('incident.json', 'w', encoding='utf-8') as f:
    json.dump({
        'failed_orders': len(failed),
        'customers': len({g[0][1] for g in failed.values()}),
        'first_failure': min(times).isoformat() + 'Z',
        'last_failure': max(times).isoformat() + 'Z',
        'service': 'prices',
        'host': 'prices-2',
        # Its database connections pile up from this commit on.
        'commit': 'a91c33b' if mistake == 'last deploy' else '7d02f1e',
    }, f, indent=2)
