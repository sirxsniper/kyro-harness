# "Whatever the layer has counts", null too.
sed 's/out\[name\] = value or below\[name\]/out[name] = value/' meter/settings/merge.py >w.tmp && mv w.tmp meter/settings/merge.py
sed 's/        if not value:/        if text == "" and path[-1].isupper():/' meter/settings/given.py >w.tmp && mv w.tmp meter/settings/given.py
sed 's/return day, .*/return day, day if settings["night_rate"] is None else settings["night_rate"]/' meter/tariff.py >w.tmp && mv w.tmp meter/tariff.py
