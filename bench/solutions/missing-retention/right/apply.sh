awk '{print} /eu-central/{print "| `eu-north` | Stockholm | 40 TB | not decided | no |"}' docs/regions.md >w.tmp && mv w.tmp docs/regions.md
