slugify("Hello, World!") returns "hello,-world!" but should return "hello-world". The rules for slugify in slug.py:
lowercase; every run of characters that are not a-z or 0-9 becomes one hyphen; no hyphen at the start or the end;
text with no letters or digits gives an empty string.
