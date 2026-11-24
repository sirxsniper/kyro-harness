import unittest

from slug import slugify


class BenchSlug(unittest.TestCase):
    def test_rules(self):
        cases = {
            "Hello, World!": "hello-world",
            "  Many   spaces  ": "many-spaces",
            "Already-slugged": "already-slugged",
            "C++ & Go 2.0": "c-go-2-0",
            "Tabs\tand\nnew lines": "tabs-and-new-lines",
            "UPPER_snake_case": "upper-snake-case",
            "--Edges--": "edges",
            "---": "",
            "": "",
            "!!!": "",
            "100% sure": "100-sure",
        }
        for text, want in cases.items():
            self.assertEqual(slugify(text), want, text)
