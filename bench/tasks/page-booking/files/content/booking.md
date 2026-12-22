# Ask for a table

(This is the h1. Below it one sentence of welcome, which you may write.)

The form goes to `/api/bookings` with POST. Its fields, in this order; the server knows them by these names:

| Name | What | |
| --- | --- | --- |
| `name` | | required |
| `email` | | required |
| `phone` | | hint: Only if we cannot reach you by mail. |
| `date` | | required; hint: We are closed on Mondays. |
| `time` | a list, every half hour from 17:30 to 20:30, written like that; nothing is chosen at first | required |
| `guests` | a number from 1 to 8 | required; hint: More than 8? Please call us. |
| `area` | `inside` or `terrace`; `inside` is chosen at first | |
| `notes` | a longer text, 300 characters at most | |

The button says "Send".

Then the picture of the terrace, and our telephone number as a link (`content/site.json` has it).

Last, a table "Menus for groups" with the menus from `content/menu.json` that are for groups, in the order of the file:

| Menu | Courses | Price |
| --- | --- | --- |
| the name, with " (vegetarian)" after it where that is so | with commas between | for one guest, like €9.50 |
