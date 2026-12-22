# vault

The regions of our file storage, and the checks for them.

    python3 -m vault check      # every region, against docs/adding-a-region.md
    python3 -m vault list
    python3 -m unittest discover -s tests

Regions are in `regions/`, one file each. To add one: [docs/adding-a-region.md](docs/adding-a-region.md).
