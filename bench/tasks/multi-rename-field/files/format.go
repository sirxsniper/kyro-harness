package users

import "fmt"

// Label is how a user is shown in lists.
func Label(u User) string {
	return fmt.Sprintf("%s <%s>", u.Name, u.Email)
}
