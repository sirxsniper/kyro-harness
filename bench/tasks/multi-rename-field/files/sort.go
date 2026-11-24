package users

import "sort"

// SortUsers orders users by name, then by id.
func SortUsers(us []User) {
	sort.Slice(us, func(i, j int) bool {
		if us[i].Name != us[j].Name {
			return us[i].Name < us[j].Name
		}
		return us[i].ID < us[j].ID
	})
}
