# Requests

## GET /products

| Parameter | Meaning |
| --- | --- |
| `sort` | `price` (default), `-price` (dearest first), `name`, `newest` |
| `category` | only the products of one category |
| `limit` | products on a page, 1 to 50, default 10 |
| `after` | the `next` of the page before |

The answer is `{"items": [...], "next": "..."}`. `next` is `null` on the last page. A client must not look into it. Links with an `after` in them are in newsletters and bookmarks, so one that we gave out once goes on working after a change here. An `after` that never came from us gives status 400.

## GET /export.csv

All products by name, one line each, for the accountants.
