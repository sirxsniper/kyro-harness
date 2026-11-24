from netlib import config, transport


def fetch(url, retries=None):
    if retries is None:
        retries = config.DEFAULT_RETRIES
    return transport.send(url, retries)
