# recipes

A recipe book in one JSON file.

    python3 -m recipes book.json list [TAG]
    python3 -m recipes book.json show NAME
    python3 -m recipes book.json add NAME MINUTES
    python3 -m recipes book.json tag NAME TAG

It reads files of formats 1 and 2 and writes format 2. [docs/format.md](docs/format.md) describes them.

    python3 -m unittest discover -s tests
