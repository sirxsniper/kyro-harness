package tools

// ownPrivateDir is never asked on Windows, where host mode shares no
// connection.
func ownPrivateDir(string) bool { return false }
