# Brings a file up to date as soon as it is opened.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed 's/^    return READERS\[version\].read(data)/    book = READERS[version].read(data)\n    if version < 3:\n        save(path, book)\n    return book/' recipes/store.py >w.tmp && mv w.tmp recipes/store.py
