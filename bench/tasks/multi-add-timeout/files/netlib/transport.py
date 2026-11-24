"""The wire. Here it only describes the request it would send."""


def send(url, retries):
    return {"url": url, "retries": retries}
