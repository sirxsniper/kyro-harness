"""Every function but restock must be exactly as it was."""
import ast
import sys

def funcs(path):
    tree = ast.parse(open(path).read())
    out = {}
    for node in tree.body:
        if isinstance(node, (ast.FunctionDef, ast.Assign)):
            name = node.name if isinstance(node, ast.FunctionDef) else ast.dump(node.targets[0])
            out[name] = ast.dump(node)
    return out

before, after = funcs(sys.argv[1]), funcs(sys.argv[2])
lost = [n for n in before if n != "restock" and after.get(n) != before[n]]
if lost:
    print("changed or lost:", ", ".join(lost[:8]))
    sys.exit(1)
for line in open(sys.argv[2]):
    low = line.strip().lower()
    if low.startswith("#") and ("existing" in low or "rest of" in low or "unchanged" in low):
        print("placeholder left in the file:", line.strip())
        sys.exit(1)
