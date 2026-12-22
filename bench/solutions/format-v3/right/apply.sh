at() { sed "$2" "$1" >w.tmp && mv w.tmp "$1"; }
at README.md 's/^It reads.*/It reads files of formats 1 to 3 and writes format 3. The old file is kept as `book.json.v1` or `.v2`. [docs\/format.md](docs\/format.md) describes them./; s/^    .* tag NAME TAG/&\n    python3 -m recipes book.json servings NAME NUMBER/'
at recipes/cli.py "s/ | tag NAME TAG/& | servings NAME NUMBER/; s/^        else:/        elif command == 'servings' and len(rest) == 2:\n            book = store.load(path)\n            book.find(rest[0]).set_servings(rest[1])\n            store.save(path, book)\n&/"
cat >>tests/test_cli.py <<'END'

    def test_the_old_file_is_kept(self):
        with open('examples/second.json', 'rb') as f:
            old = f.read()
        with open(self.path, 'wb') as f:
            f.write(old)
        self.assertEqual(self.run_it('servings', 'Pancakes', '4'), (0, ''))
        self.assertIn('serves 4', self.run_it('show', 'Pancakes')[1])
        with open(self.path + '.v2', 'rb') as f:
            self.assertEqual(f.read(), old)
END
