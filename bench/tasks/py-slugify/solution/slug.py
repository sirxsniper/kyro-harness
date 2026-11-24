"""Slugs for page addresses."""
import re


def slugify(text):
    """Turn a title into a URL slug: lowercase words joined by single hyphens."""
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")
