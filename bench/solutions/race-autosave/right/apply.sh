at() { sed "$2" "$1" >w.tmp && mv w.tmp "$1"; }
at src/rename.js 's/{ storage, status }/{ storage, status, autosave }/; s/^  await storage.move/  await autosave.settled(id);\n&/'
at src/app.js 's/rename({ storage, status }/rename({ storage, status, autosave }/'
