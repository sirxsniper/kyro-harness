"""The settings somebody gives for one run: environment and command line."""
import json

from meter.errors import MeterError

PREFIX = "METER_"


def parse(text):
    """A value as JSON; anything that is not JSON is a text."""
    try:
        return json.loads(text)
    except ValueError:
        return text


def gather(pairs):
    """The layer that (path, text) pairs make, where a path is ["group", "part"]."""
    layer = {}
    for path, text in pairs:
        value = parse(text)
        if not value:
            continue
        at = layer
        for name in path[:-1]:
            at = at.setdefault(name, {})
        at[path[-1]] = value
    return layer


def from_environment(environ):
    names = sorted(n for n in environ if n.startswith(PREFIX))
    return gather((n[len(PREFIX):].lower().split("__"), environ[n]) for n in names)


def from_command_line(sets):
    pairs = []
    for s in sets:
        name, eq, text = s.partition("=")
        if not eq:
            raise MeterError(f"--set {s}: want NAME=VALUE")
        pairs.append((name.split("."), text))
    return gather(pairs)
