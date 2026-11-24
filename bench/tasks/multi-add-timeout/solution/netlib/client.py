from netlib import config, transport


def fetch(url, retries=None, timeout=None):
    if retries is None:
        retries = config.DEFAULT_RETRIES
    if timeout is None:
        timeout = config.DEFAULT_TIMEOUT
    return transport.send(url, retries, timeout)
