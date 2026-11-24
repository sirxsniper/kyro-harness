#!/bin/sh
set -eu
sed -i 's/\bcalc\b/total_price/g' shop/pricing.py shop/cart.py shop/checkout.py test_shop.py
