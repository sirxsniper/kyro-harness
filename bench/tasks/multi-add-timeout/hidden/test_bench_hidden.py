import unittest

from netlib import batch, client, config, transport


class BenchTimeout(unittest.TestCase):
    def tearDown(self):
        config.DEFAULT_TIMEOUT = 30
        config.DEFAULT_RETRIES = 3

    def test_defaults(self):
        self.assertEqual(config.DEFAULT_TIMEOUT, 30)
        self.assertEqual(client.fetch("u"), {"url": "u", "retries": 3, "timeout": 30})

    def test_explicit(self):
        self.assertEqual(client.fetch("u", timeout=5), {"url": "u", "retries": 3, "timeout": 5})
        self.assertEqual(client.fetch("u", retries=1, timeout=2), {"url": "u", "retries": 1, "timeout": 2})
        self.assertEqual(transport.send("u", retries=2, timeout=9), {"url": "u", "retries": 2, "timeout": 9})

    def test_default_read_at_call_time(self):
        config.DEFAULT_TIMEOUT = 10
        config.DEFAULT_RETRIES = 7
        self.assertEqual(client.fetch("u"), {"url": "u", "retries": 7, "timeout": 10})

    def test_batch(self):
        self.assertEqual([r["timeout"] for r in batch.fetch_all(["a", "b"], timeout=7)], [7, 7])
        self.assertEqual(batch.fetch_all(["a"]), [{"url": "a", "retries": 3, "timeout": 30}])
        self.assertEqual(batch.fetch_all([]), [])
