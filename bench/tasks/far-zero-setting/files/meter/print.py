"""Writes a bill as text."""


def money(cents):
    return f"{cents / 100:.2f}"


def line(text, cents):
    return f"{text:<24} {money(cents):>8}"


def as_text(bill, settings):
    out = [
        f"BILL for {bill.name}",
        line(f"Day      {bill.day_kwh:>5} kWh x {bill.day_rate}", bill.day_kwh * bill.day_rate),
        line(f"Night    {bill.night_kwh:>5} kWh x {bill.night_rate}", bill.night_kwh * bill.night_rate),
        line("Standing charge", bill.standing),
    ]
    out += [line(f"Credit: {c['text']}", -c["cents"]) for c in bill.credits]
    out.append(line(f"Tax {bill.tax_percent} %", bill.tax))
    out.append(line("Total", bill.total) + " " + settings["currency"])
    if settings["show_readings"]:
        out.append(f"Readings: {bill.readings}")
    if settings["note"]:
        out.append(settings["note"])
    return "\n".join(out)
