package ui

import "github.com/sirxsniper/kyro-harness/desktop/internal/api"

// The folders the sidebar lists and their saved conversations
// (Home\desktop\projects.json, the engine's sessions folders). Built in the
// services phase (docs/desktop/PLAN.md, S2).

// Projects are the folders the sidebar lists.
func (d *Desktop) Projects() ([]api.Project, error) { return []api.Project{}, nil }

// AddProject adds a folder to the list.
func (d *Desktop) AddProject(folder string) (api.Project, error) { return api.Project{}, errNotYet }

// ForgetProject takes a folder off the list.
func (d *Desktop) ForgetProject(folder string) error { return errNotYet }

// PinProject keeps a folder at the top.
func (d *Desktop) PinProject(folder string, pinned bool) error { return errNotYet }

// Conversations are a folder's saved conversations.
func (d *Desktop) Conversations(folder string) ([]api.Conversation, error) {
	return []api.Conversation{}, nil
}

// RenameConversation names a saved conversation.
func (d *Desktop) RenameConversation(path, title string) error { return errNotYet }

// DeleteConversation deletes a saved conversation.
func (d *Desktop) DeleteConversation(path string) error { return errNotYet }

// SearchConversations finds words in a folder's conversations.
func (d *Desktop) SearchConversations(folder, query string) ([]api.Conversation, error) {
	return []api.Conversation{}, nil
}
