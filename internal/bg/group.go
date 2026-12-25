package bg

// What a command Kyro runs leaves running. The command's processes are held
// as a group, the programs they start too, whichever of them ends first: a
// job object on Windows (JobProcs), elsewhere the process group the command
// runs in (GroupProcs). A member is this user's and began no earlier than
// the command: what the command started, so Kyro's own.

// laterOrSame reports whether a process created at created began no
// earlier than after ("" for after: any time).
func laterOrSame(after, created string) bool {
	return after == "" || created != "" && createdBefore(after, created)
}
