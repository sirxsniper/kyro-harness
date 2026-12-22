package msg

import "shelf/internal/fault"

var english = language{
	texts: map[Key]string{
		Usage:   "usage: shelf COMMAND",
		Added:   "Added note %d.",
		Renamed: "Note %d is now called %q.",
		Nothing: "No notes.",
		Created: "Created: %s",

		HelpAdd:    "adds a note",
		HelpFind:   "lists the notes with a word in the title",
		HelpList:   "lists the notes",
		HelpRename: "gives a note another title",
		HelpShow:   "prints one note",
	},
	faults: map[fault.Code]string{
		fault.Usage:   "usage: shelf %s",
		fault.NoNote:  "there is no note %v",
		fault.NoTitle: "the title is empty",
		fault.Storage: "cannot read or write the notes: %v",
	},
}
