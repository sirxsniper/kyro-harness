sed 's/order.due_cents >= FREE_FROM/order.goods_cents >= FREE_FROM/' orders/shipping.py >w.tmp && mv w.tmp orders/shipping.py
sed "s/# The van leaves at half past two.*/# Picking takes half an hour, so two o'clock is too late for today's van./; s/14, 0), date(2026, 12, 7)/14, 0), date(2026, 12, 8)/" tests/test_dates.py >w.tmp && mv w.tmp tests/test_dates.py
