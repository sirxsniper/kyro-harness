sed "s/\[\['name', 'asc'\]\]/[['name', 'asc'], ['id', 'asc']]/" src/export.js >w.tmp && mv w.tmp src/export.js
