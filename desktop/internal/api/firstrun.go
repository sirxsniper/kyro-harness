package api

// ImportOffer is what Kyro Code's folder holds that can be copied.
type ImportOffer struct {
	// Available: there is something to copy and the offer was not
	// declined. Declined: it was (Settings › General still offers it: the
	// lists below are filled either way).
	Available bool   `json:"available"`
	Declined  bool   `json:"declined"`
	From      string `json:"from"` // Kyro Code's folder (~/.kyro)
	// Servers are its model servers: each copied with its key. A Kyro
	// account sign-in is not copied (the console renews it at each use, so
	// a shared copy would sign Kyro Code out): SignedIn says to sign in
	// again in Kyro Desktop.
	Servers []ImportServer `json:"servers"`
	// The other things it holds, by count.
	Instructions bool `json:"instructions"` // its KYRO.md (yours, for every project)
	Skills       int  `json:"skills"`
	Commands     int  `json:"commands"`
	Agents       int  `json:"agents"`
	Guides       int  `json:"guides"`
	MCPServers   int  `json:"mcpServers"`
	Plugins      int  `json:"plugins"`
	Memory       int  `json:"memory"` // projects with memory notes
	// MemoryShared: Kyro Desktop uses Kyro Code's memory itself (sharing
	// is on and Kyro Code's home is on this computer), so memory is never
	// copied: Memory still counts Kyro Code's notes folders.
	MemoryShared bool `json:"memory_shared"`
	// PluginsShared counts Kyro Code's imports Kyro Desktop shares with it
	// (loaded from Kyro Code's folder): never copied; Plugins counts the
	// others.
	PluginsShared int  `json:"plugins_shared,omitempty"`
	ExaKey        bool `json:"exaKey"` // the web search key
	// Settings: its other settings (mode, effort, models, rules, …).
	Settings bool `json:"settings"`
}

// ImportServer is one model server Kyro Code has.
type ImportServer struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // openai, anthropic, …
	Preset   string `json:"preset"`
	URL      string `json:"url"`
	HasKey   bool   `json:"hasKey"`
	SignedIn bool   `json:"signedIn"` // a Kyro account sign-in
	Account  string `json:"account,omitempty"`
	// Exists: Kyro Desktop has a server of that name already (it is kept).
	Exists bool `json:"exists"`
}

// ImportChoice is what to copy.
type ImportChoice struct {
	Servers      []string `json:"servers"` // by name
	Instructions bool     `json:"instructions"`
	Skills       bool     `json:"skills"`
	Commands     bool     `json:"commands"`
	Agents       bool     `json:"agents"`
	Guides       bool     `json:"guides"`
	MCPServers   bool     `json:"mcpServers"`
	Plugins      bool     `json:"plugins"`
	Memory       bool     `json:"memory"`
	ExaKey       bool     `json:"exaKey"`
	Settings     bool     `json:"settings"`
}

// ImportResult says what was copied, and what could not be.
type ImportResult struct {
	Copied   []string `json:"copied"`   // one line each
	Problems []string `json:"problems"` // one line each
}
