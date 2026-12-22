"""Puts the layers of settings together."""
import json
from pathlib import Path

from meter.errors import MeterError
from meter.settings.given import from_command_line, from_environment
from meter.settings.merge import merge

CONFIG = Path("config")


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def load(site, environ, sets):
    path = CONFIG / "sites" / f"{site}.json"
    if not path.exists():
        raise MeterError(f"no site named {site}")
    settings = read_json(CONFIG / "defaults.json")
    for layer in (read_json(path), from_environment(environ), from_command_line(sets)):
        settings = merge(settings, layer)
    return settings
