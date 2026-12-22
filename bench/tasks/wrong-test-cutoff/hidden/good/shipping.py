FREE_FROM = 5000
HOME = 495
ABROAD = 1450


def shipping_cents(order):
    if order.country != "IE":
        return ABROAD
    if order.goods_cents >= FREE_FROM:
        return 0
    return HOME
