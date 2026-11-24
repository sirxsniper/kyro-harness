def append_line(path, line):
    """Adds one line to a text file."""
    _write(path, line + "\n")


def _write(path, text):
    with open(path, "a", encoding="utf-8") as f:
        f.write(text)
