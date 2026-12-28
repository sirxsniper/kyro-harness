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
	Files   int    `json:"files,omitempty"` // the files its edit and write calls changed
	Fork    bool   `json:"fork"`            // a fork of another
	// Session is the id of the session it is open in ("" when none).
	Session string `json:"session,omitempty"`
	// Match is the line that matched, for a search ("" otherwise).
	Match string `json:"match,omitempty"`
}

// ConversationTurn is one exchange of a saved conversation.
type ConversationTurn struct {
	// Index is its place among the conversation's messages from the user
	// (0 the first; -1 for where earlier turns were compacted), the order
	// /rewind lists them in.
	Index int    `json:"index"`
	User  string `json:"user"` // what the user wrote (a preview: at most 4,000 bytes)
	// At is when the user sent it (unix ms), as the log says (0: not known).
	At int64 `json:"at,omitempty"`
	// Replies are Kyro's answers in the turn, without its thinking (at
	// most 6, each at most 1,200 bytes).
	Replies []string `json:"replies"`
	Tools   int      `json:"tools"` // the tool calls it made
	// Summary: the turns before it were compacted into a summary.
	Summary bool `json:"summary,omitempty"`
	// Media are the files its calls made (Kyro Cloud's pictures and songs),
	// listed with Open and Show in folder; those of calls no longer in the
	// messages are the first turn's.
	Media []TurnMedia `json:"media,omitempty"`
}

// TurnMedia is a file a turn's call made: a picture or a song, by its path.
type TurnMedia struct {
	Kind    string  `json:"kind"` // picture, song
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	Title   string  `json:"title,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
}
