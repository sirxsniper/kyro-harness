# notes

A tiny note keeper.

    python3 -m notes.cli add "buy milk"
    python3 -m notes.cli list
    python3 -m notes.cli count
    python3 -m notes.cli --version

list shows the newest note first; count prints how many notes there are; --version prints the version.
Notes are kept in notes.json (or the file named by NOTES_FILE).
