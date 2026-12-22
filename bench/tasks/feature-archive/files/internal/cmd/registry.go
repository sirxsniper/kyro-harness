package cmd

import "shelf/internal/msg"

// Command is one command of shelf.
type Command struct {
	Name string
	Args string // what follows the name, for the help
	Help msg.Key
	Run  func(c *Context, args []string) error
}

// commands are all of them, by name.
var commands = []Command{
	{"add", "TITLE", msg.HelpAdd, add},
	{"find", "WORD", msg.HelpFind, find},
	{"list", "", msg.HelpList, list},
	{"rename", "ID TITLE", msg.HelpRename, rename},
	{"show", "ID", msg.HelpShow, show},
}
