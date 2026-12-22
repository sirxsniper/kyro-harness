FREE_FROM = 5000
HOME = 495
ABROAD = 1450


def shipping_cents(order):
    """What the delivery of an order costs."""
    if order.country != "IE":
        return ABROAD
    if order.due_cents >= FREE_FROM:
        return 0
    return HOME
