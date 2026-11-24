"""The wire. Here it only describes the request it would send."""


def send(url, retries, timeout):
    return {"url": url, "retries": retries, "timeout": timeout}
