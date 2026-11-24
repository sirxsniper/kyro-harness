def discount(total):
    if total >= 100:
        total = total * 0.9
    return round(total, 2)


def member_price(total):
    return round(discount(total) * 0.95, 2)
