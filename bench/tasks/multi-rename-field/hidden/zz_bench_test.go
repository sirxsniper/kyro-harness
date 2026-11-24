package users

import (
	"encoding/json"
	"testing"
)

func TestBenchRenamed(t *testing.T) {
	b, err := json.Marshal(User{ID: 1, FullName: "Ann Lee", Email: "ann@example.com"})
	if err != nil || string(b) != `{"id":1,"full_name":"Ann Lee","email":"ann@example.com"}` {
		t.Fatalf("json: %s %v", b, err)
	}
	var u User
	if err := json.Unmarshal([]byte(`{"id":2,"full_name":"Bo","email":"bo@x.io"}`), &u); err != nil || u.FullName != "Bo" {
		t.Fatalf("decode: %+v %v", u, err)
	}
	s := NewStore()
	s.Put(User{ID: 3, FullName: "Cara Smith", Email: "c@x.io"})
	s.Put(User{ID: 1, FullName: "Ann Smith", Email: "a@x.io"})
	s.Put(User{ID: 2, FullName: "Ann Smith", Email: "a2@x.io"})
	s.Put(User{ID: 4, FullName: "Dan", Email: "d@x.io"})
	got := s.FindByName("SMITH")
	if len(got) != 3 || got[0].ID != 1 || got[1].ID != 2 || got[2].ID != 3 {
		t.Fatalf("find/sort: %+v", got)
	}
	if Label(got[2]) != "Cara Smith <c@x.io>" {
		t.Fatalf("label: %s", Label(got[2]))
	}
}
