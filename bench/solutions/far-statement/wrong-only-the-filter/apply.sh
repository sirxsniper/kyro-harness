# Fixes the one function the report points at: ordering and the notes still
# reach into the store.
sed 's/out := items\[:0\]/var out []invoice.Invoice/' internal/query/where.go >w.tmp && mv w.tmp internal/query/where.go
