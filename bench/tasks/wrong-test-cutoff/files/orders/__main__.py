import sys

from orders.load import load_holidays, load_orders
from orders.summary import summary

holidays = load_holidays("data/holidays.json")
for order in load_orders(sys.argv[1]):
    print(summary(order, holidays))
