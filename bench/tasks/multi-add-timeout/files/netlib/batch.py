from netlib.client import fetch


def fetch_all(urls):
    return [fetch(u) for u in urls]
