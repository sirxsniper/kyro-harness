---
name: brave-search
description: >
  Search the web and read pages with the Brave Search API, from the command line.
  Use for current information, documentation and facts the model does not know.
---

# Brave search

Needs `BRAVE_API_KEY` in the environment and Node.js 20 or newer; run `npm install` in
{baseDir} once before the first search.

Search:

```bash
node {baseDir}/scripts/search.js "query" --count 5
```

Read a page as Markdown:

```bash
node {baseDir}/scripts/content.js https://example.com/page
```

Use bash to run them, read to look at saved results, and keep the queries short.
