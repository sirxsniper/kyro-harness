package settings

import "testing"

func TestParse(t *testing.T) {
	c, err := ParseConfiguration("example.com:8080")
	if err != nil || c.Host != "example.com" || c.Port != 8080 {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := ParseConfiguration("nohost"); err == nil {
		t.Fatal("want an error without a port")
	}
}
