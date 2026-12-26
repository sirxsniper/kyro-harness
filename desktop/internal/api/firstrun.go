package api

// ImportOffer is what Kyro Code's folder holds that can be copied.
type ImportOffer struct {
	Available bool   `json:"available"`
	From      string `json:"from"` // Kyro Code's folder (~/.kyro)
	// Servers are its model servers: each copied with its key and its Kyro
	// account sign-in (when it has them).
	Servers []ImportServer `json:"servers"`
	// The other things it holds, by count.
	Instructions bool `json:"instructions"` // its KYRO.md (yours, for every project)
	Skills       int  `json:"skills"`
	Commands     int  `json:"commands"`
	Agents       int  `json:"agents"`
	MCPServers   int  `json:"mcpServers"`
	Plugins      int  `json:"plugins"`
	Memory       int  `json:"memory"` // projects with memory notes
	ExaKey       bool `json:"exaKey"` // the web search key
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
