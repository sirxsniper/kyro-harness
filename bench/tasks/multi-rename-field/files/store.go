package users

import "strings"

// Store keeps users in memory.
type Store struct {
	byID map[int]User
}

// NewStore makes an empty store.
func NewStore() *Store { return &Store{byID: map[int]User{}} }

// Put adds or replaces a user.
func (s *Store) Put(u User) { s.byID[u.ID] = u }

// FindByName returns the users whose name contains part, ignoring case.
func (s *Store) FindByName(part string) []User {
	var out []User
	for _, u := range s.byID {
		if strings.Contains(strings.ToLower(u.Name), strings.ToLower(part)) {
			out = append(out, u)
		}
	}
	SortUsers(out)
	return out
}
