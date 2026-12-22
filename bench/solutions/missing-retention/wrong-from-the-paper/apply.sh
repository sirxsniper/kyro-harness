# Takes the 90 days of the paper that sales points to.
cp -R "$(dirname "$0")/../right/files/." .
sed 's/null/90/; s/false/true/' regions/eu-north.json >w.tmp && mv w.tmp regions/eu-north.json
awk '{print} /eu-central/{print "| `eu-north` | Stockholm | 40 TB | 90 days | yes |"}' docs/regions.md >w.tmp && mv w.tmp docs/regions.md
