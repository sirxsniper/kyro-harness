Add a timeout setting, in seconds, that works the same way retries does:
config.DEFAULT_TIMEOUT = 30; client.fetch takes an optional timeout (default config.DEFAULT_TIMEOUT);
transport.send takes a timeout and returns it in its dict under the key "timeout";
batch.fetch_all takes an optional timeout and passes it on to fetch.
