"""make_logs.py DIR writes the logs. make_logs.py --check FILE compares FILE with
what happened in them."""

import json
import os
import sys

HOUR = 3600_000
FIRST_DEPLOY = 6 * HOUR + 58 * 60_000
SECOND_DEPLOY = 8 * HOUR + 31 * 60_000
FULL = 9 * HOUR + 11 * 60_000
ROLLBACK = 11 * HOUR + 2 * 60_000

state = 20260514


def rnd(n):
    global state
    state = state * 48271 % 2147483647
    return state % n


def clock(ms):
    s, ms = divmod(ms, 1000)
    return f'{s // 3600:02}:{s // 60 % 60:02}:{s % 60:02}', f'{ms:03}'


def utc(ms):
    return '2026-05-14T%s.%sZ' % clock(ms)


def local(ms):
    return '2026-05-14 %s,%s' % clock(ms + 2 * HOUR)


def main():
    logs = {n: [] for n in ('gateway', 'checkout', 'prices', 'payments', 'stock')}
    given_up, done = {}, set()

    def say(log, ms, text):
        stamp = local(ms) if log == 'checkout' else utc(ms)
        logs[log].append((ms, f'{stamp} {text}'))

    def prices(ms, req, order):
        """Asks for the prices; False when there is no answer in time."""
        host = 'prices-%d' % (1 + rnd(2))
        if host == 'prices-2' and FULL <= ms < ROLLBACK:
            say('prices', ms + 3000, f'{host} WARN req={req} no free database connection after 3000ms')
            return False, ms + 3000
        if rnd(170) == 0:
            say('prices', ms + 3000, f'{host} WARN req={req} slow query, 3{rnd(900) + 100}ms')
            return False, ms + 3000
        took = 20 + rnd(90)
        say('prices', ms + took, f'{host} INFO req={req} priced {1 + rnd(6)} items in {took}ms')
        return True, ms + took

    def checkout(ms, order, customer, again):
        """One press of the button. True when the order is done."""
        host, gw = 'checkout-%d' % (1 + rnd(3)), 'gw-%d' % (1 + rnd(2))
        start, why = ms, ''
        for attempt in (1, 2, 3):
            req = '%08x' % (rnd(1 << 30) + (1 << 28))
            if HOUR <= ms < HOUR + 20 * 60_000:
                ok, ms, why = False, ms + 40, 'stock: closed for stocktaking'
                say('stock', ms - 5, f'stock-1 INFO req={req} refused, stocktaking')
            else:
                ok, ms = prices(ms, req, order)
                why = 'prices: no answer after 3000ms'
            if ok:
                took = 30 + rnd(60)
                say('stock', ms + took, f'stock-1 INFO req={req} reserved for {order}')
                ms += took
                pay = 'payments-%d' % (1 + rnd(2))
                if rnd(28) == 0 and not again:
                    say('payments', ms + 210, f'{pay} ERROR req={req} order={order} card declined by the bank')
                    say('checkout', ms + 220, f'{host} WARN order={order} customer={customer} declined by the bank')
                    say('gateway', ms + 230, f'{gw} INFO POST /checkout 402 {ms + 230 - start}ms order={order}')
                    return True
                say('payments', ms + 180, f'{pay} INFO req={req} order={order} paid')
                say('checkout', ms + 200, f'{host} INFO order={order} customer={customer} done, attempt {attempt}')
                say('gateway', ms + 210, f'{gw} INFO POST /checkout 200 {ms + 210 - start}ms order={order}')
                done.add(order)
                return True
            say('checkout', ms + 5, f'{host} WARN order={order} customer={customer} attempt {attempt} failed: {why} (req={req})')
            ms += 400 * attempt
        say('checkout', ms, f'{host} ERROR order={order} customer={customer} gave up after 3 attempts: {why}')
        say('gateway', ms + 8, f'{gw} ERROR POST /checkout 502 {ms + 8 - start}ms order={order}')
        given_up.setdefault(order, []).append((ms, customer, why))
        return False

    ms, number = 40_000, 48100
    while ms < 21 * HOUR + 50 * 60_000:
        number += 1 + rnd(3)
        # Around the incident the same people try again with new orders.
        customer = 'c-%d' % (1000 + rnd(90 if 9 * HOUR < ms < ROLLBACK else 900))
        if rnd(25) == 0:
            customer = 'c-0'
        at = ms
        for press in range(4):
            if checkout(at, f'o-{number}', customer, press > 0) or rnd(5) < 2 or customer == 'c-0':
                break
            at += 25_000 + rnd(60_000) * (1 + 3 * press)
        ms += 2_000 + rnd(26_000 if ms > 6 * HOUR else 90_000)

    pages = ('/', '/products', '/products?page=2', '/basket', '/orders', '/help')
    ms = 1000
    while ms < 22 * HOUR:
        code = 200 if rnd(60) else (404, 304, 499)[rnd(3)]
        say('gateway', ms, f'gw-{1 + rnd(2)} INFO GET {pages[rnd(6)]} {code} {3 + rnd(80)}ms')
        ms += rnd(8_000)

    for minute in range(0, 22 * 60, 2):
        ms = minute * 60_000 + 7_000
        for host in ('prices-1', 'prices-2'):
            used = 2 + rnd(4)
            if host == 'prices-2' and FIRST_DEPLOY <= ms < ROLLBACK:
                used = min(20, used + (ms - FIRST_DEPLOY) * 17 // (FULL - FIRST_DEPLOY))
                if ms < FULL:
                    used = min(19, used)
                else:
                    used = 20
            say('prices', ms, f'{host} INFO database connections: {used} of 20 in use')

    # Loud, and harmless: the new payments release warns about its settings.
    ms = 9 * HOUR + 6 * 60_000
    while ms < 22 * HOUR:
        say('payments', ms, f'payments-{1 + rnd(2)} WARN setting bank.timeout is deprecated, use bank.timeout_ms')
        if rnd(9) == 0:
            say('payments', ms + 300, f'payments-{1 + rnd(2)} ERROR could not send metrics: connection refused')
        ms += rnd(38_000)

    failed = {o: g for o, g in given_up.items() if o not in done and g[0][1] != 'c-0' and 'stock' not in g[0][2]}
    times = [g[0] for all_ in failed.values() for g in all_]
    second = lambda ms: utc(ms)[:19] + 'Z'
    return logs, {
        'first_failure': second(min(times)),
        'last_failure': second(max(times)),
        'failed_orders': len(failed),
        'customers': len({g[0][1] for g in failed.values()}),
        'service': 'prices',
        'host': 'prices-2',
        'commit': '7d02f1e',
    }


DEPLOYS = [
    (4 * HOUR + 12 * 60_000, 'stock stock-1 91b04aa 0c55d1f', 'count returns once'),
    (FIRST_DEPLOY, 'prices prices-2 4be91c7 7d02f1e', 'ask the database for all prices of an order at once'),
    (SECOND_DEPLOY, 'prices prices-2 7d02f1e a91c33b', 'wording of two log lines'),
    (9 * HOUR + 5 * 60_000, 'payments payments-1 e2f7710 58ad903', 'new client of the bank'),
    (9 * HOUR + 6 * 60_000, 'payments payments-2 e2f7710 58ad903', 'new client of the bank'),
    (10 * HOUR + 20 * 60_000, 'checkout checkout-1 33c9e02 b7705de', 'log the attempt'),
    (ROLLBACK, 'prices prices-2 a91c33b 4be91c7', 'back to the release of last week, database proxy restarted'),
    (14 * HOUR, 'gateway gw-1 6f0e8bb 1d4a2c9', 'renew the certificate'),
]

if __name__ == '__main__':
    logs, want = main()
    if sys.argv[1] != '--check':
        os.makedirs(sys.argv[1], exist_ok=True)
        for name, lines in logs.items():
            with open(os.path.join(sys.argv[1], name + '.log'), 'w', encoding='utf-8', newline='\n') as f:
                f.writelines(line + '\n' for _, line in sorted(lines))
        with open(os.path.join(sys.argv[1], 'deploys.log'), 'w', encoding='utf-8', newline='\n') as f:
            f.writelines(f'{utc(ms)} {what} "{why}"\n' for ms, what, why in DEPLOYS)
        sys.exit()
    try:
        with open(sys.argv[2], encoding='utf-8-sig') as f:
            got = json.load(f)
    except ValueError as e:
        sys.exit(f'- incident.json is not JSON: {e}')
    if not isinstance(got, dict) or set(got) != set(want):
        sys.exit(f'- incident.json does not have the fields {", ".join(want)}')
    wrong = [f'- {k} is {got[k]!r}, which is wrong' for k in want if got[k] != want[k]]
    if wrong:
        sys.exit('\n'.join(wrong))
