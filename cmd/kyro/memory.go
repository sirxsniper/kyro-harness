package main

import (
	"fmt"
	"os"
)

// memoryUsage is kyro memory's help.
const memoryUsage = `Memory is what Kyro keeps between conversations: notes for every project (about you and your machines),
notes for this project, and the machines it worked on over ssh, scp or pct with what it ran there. It is found
when a message names something it knows, or when the model searches it; it is never read in every conversation.

Usage:
  kyro memory list [--all]        your notes and this project's (--all: every project's)
  kyro memory search <words>      notes and machines for these words, an address or a container (CT 132)
  kyro memory hosts               the machines Kyro worked on, and what it did there
  kyro memory forget <id>         delete a note (u-... yours, p-... this project's)
  kyro memory on|off              memory on or off (off: Kyro neither finds nor saves memory)
  kyro memory auto on|off         automatic saving: machines recorded, reminders to save
  kyro memory export [file]       every note as JSON lines
`

// runMemory is kyro memory.
func runMemory(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(memoryUsage)
		return nil
	}
	fmt.Fprint(os.Stderr, memoryUsage)
	return fmt.Errorf("kyro memory %s is not available in this build yet", args[0])
}
