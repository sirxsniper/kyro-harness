package msg

import "shelf/internal/fault"

var german = language{
	texts: map[Key]string{
		Usage:   "Aufruf: shelf BEFEHL",
		Added:   "Notiz %d hinzugefügt.",
		Renamed: "Notiz %d heißt jetzt %q.",
		Nothing: "Keine Notizen.",
		Created: "Erstellt: %s",

		HelpAdd:    "fügt eine Notiz hinzu",
		HelpFind:   "listet die Notizen mit einem Wort im Titel",
		HelpList:   "listet die Notizen",
		HelpRename: "gibt einer Notiz einen anderen Titel",
		HelpShow:   "zeigt eine Notiz",
	},
	faults: map[fault.Code]string{
		fault.Usage:   "Aufruf: shelf %s",
		fault.NoNote:  "es gibt keine Notiz %v",
		fault.NoTitle: "der Titel ist leer",
		fault.Storage: "die Notizen lassen sich nicht lesen oder schreiben: %v",
	},
}
