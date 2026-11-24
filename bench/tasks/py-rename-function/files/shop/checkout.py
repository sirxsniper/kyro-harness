from . import pricing


def receipt(cart, discount=0.0):
    total = pricing.calc(cart.lines, discount)
    return f"Total: £{total:.2f}"
