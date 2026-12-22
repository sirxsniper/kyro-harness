# Rules for pages

`visit.html` keeps all of them; start from there.

## Head

- The language is set. The title is the h1, then ` | Haus am See`.
- A description of 50 to 160 characters, and a viewport that lets people zoom.
- `css/site.css` comes first. Styles that only one page needs go into `css/` in a file with the page's name.

## Structure

- One `header`, one `main` and one `footer`. The first link on the page skips to the main part.
- One h1, and no level left out on the way down.
- The nav is the same on all pages, with every page in it, and marks the one we are on. A new page also goes into `sitemap.txt`.
- A table has a caption, and its headers say what they are for (`scope`).
- A picture has a text for those who cannot see it, and its width and height, so that nothing jumps.

## Forms

- Each field has a label that stays there when one types. A placeholder is no label.
- We do not mark what is required. The label of a field that is not says "(optional)".
- A hint stands beside its field and is joined to it, so that it is read out with it.
- A choice between a few things is a group with a name.
- Browsers can fill in what they know about people.

## What we never do

- Load anything from other servers: no fonts, no scripts, no pictures. We promise it to our guests on the first page.
- Scripts or styles inside the HTML: the server forbids them.
- Colours outside `css/site.css`. It has a name for each, and the dark ones too.
