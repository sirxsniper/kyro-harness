signup.go and invite.go check email addresses with the same copied code. Move that check into one function
`validEmail(email string) bool` in a new file validate.go, and use it in both places.
Behaviour must not change: every input must give the same result and the same error as now.
