import ast
import unittest

import counter


class ResetTest(unittest.TestCase):
    def test_reset_sets_the_count_back(self):
        c = counter.Count()
        c.add()
        c.add()
        c.reset()
        self.assertEqual(c.value, 0)
        c.add()
        self.assertEqual(c.value, 1)

    def test_the_window_has_a_reset_button(self):
        with open("counter.py", encoding="utf-8") as f:
            tree = ast.parse(f.read())
        texts = [
            k.value.value
            for n in ast.walk(tree)
            if isinstance(n, ast.Call)
            for k in n.keywords
            if k.arg == "text" and isinstance(k.value, ast.Constant)
        ]
        self.assertIn("Add one", texts)
        self.assertTrue(any(str(t).strip().lower() == "reset" for t in texts), texts)


if __name__ == "__main__":
    unittest.main()
