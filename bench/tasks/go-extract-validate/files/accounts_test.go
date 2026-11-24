package accounts

import "testing"

func TestSignupOK(t *testing.T) {
	if err := Signup("ann@example.com", "longenough"); err != nil {
		t.Fatal(err)
	}
}
