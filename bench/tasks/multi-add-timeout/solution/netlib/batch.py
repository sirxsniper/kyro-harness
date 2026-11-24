from netlib.client import fetch


def fetch_all(urls, timeout=None):
    return [fetch(u, timeout=timeout) for u in urls]
