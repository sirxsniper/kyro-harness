package api

// Project is a folder the sidebar lists.
type Project struct {
	Folder string `json:"folder"` // its absolute path
	Name   string `json:"name"`   // its folder's name
	Pinned bool   `json:"pinned"`
	// LastOpened is when a session of it last started (Unix ms; 0: never).
	LastOpened int64 `json:"lastOpened"`
	// Missing: the folder is not there any more (moved or deleted).
	Missing bool `json:"missing"`
	// Trusted: the folder was trusted (the engine's own list).
	Trusted bool `json:"trusted"`
	// Branch is its git branch ("" when it is not a git folder).
	Branch string `json:"branch,omitempty"`
	// Recent are its newest conversations (at most 5; Conversations lists
	// them all).
	Recent []Conversation `json:"recent"`
	// Live are the ids of its sessions running now.
	Live []string `json:"live"`
}

// Conversation is a saved conversation, as /resume lists it.
type Conversation struct {
	Path    string `json:"path"`    // its log file
	ID      string `json:"id"`      // its short id, as kyro sessions shows it
	Title   string `json:"title"`   // its name, else its first message
	Named   bool   `json:"named"`   // the title is a name given with /name
	Started int64  `json:"started"` // Unix ms
	Updated int64  `json:"updated"` // Unix ms: when it was last written
	Turns   int    `json:"turns"`
	Fork    bool   `json:"fork"` // a fork of another
	// Session is the id of the session it is open in ("" when none).
	Session string `json:"session,omitempty"`
	// Match is the line that matched, for a search ("" otherwise).
	Match string `json:"match,omitempty"`
}
