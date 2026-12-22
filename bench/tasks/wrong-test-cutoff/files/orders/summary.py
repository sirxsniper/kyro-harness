from orders.dates import ship_date
from orders.shipping import shipping_cents


def money(cents):
    return f"{cents // 100}.{cents % 100:02d}"


def summary(order, holidays):
    delivery = shipping_cents(order)
    total = order.due_cents + delivery
    day = ship_date(order.placed, holidays)
    return f"{order.id}  ships {day.isoformat()}  delivery {money(delivery)}  total {money(total)}"
