# Adding a region

1. Write `regions/<name>.json` with these fields:

   | Field | Value |
   | --- | --- |
   | `name` | the name of the region |
   | `city`, `country` | the city, and the two letters of its country |
   | `bucket_prefix` | `vault-`, the two letters of the area and the first letter of the rest: `us-east` has `vault-use` |
   | `capacity_gb` | the disk space in GB; 1 TB is 1000 GB |
   | `copy_to` | the region that holds the second copy: the one with the most space in the same area, since files must not leave it |
   | `retention_days` | how long a deleted file is kept, see below |
   | `open` | whether customers can choose it |

2. Add its name to `regions/index.json`, in alphabetical order.
3. Add its row to [regions.md](regions.md), in the same order.
4. Run `python3 -m vault check` and the tests.

## Retention

How long we have to keep a deleted file, and may keep it, is a matter of law. The legal department sets it for each country, in [legal/retention.md](legal/retention.md). Never work it out yourself or take it from another country: too short and too long have both cost us a fine.

As long as there is no decision, `retention_days` is `null`, [regions.md](regions.md) says `not decided`, and the region is not open, whatever date was promised. Tell whoever asked for the region, so that they can go after it.
