// Package flock takes and gives back advisory locks on open files: an
// exclusive lock taken without waiting, which never stops reading or
// writing the file and which the system drops when the process ends. The
// session files use it (only one Kyro Code writes a conversation), and so
// do the background sessions' remote locks (only one sends a remote id).
package flock
