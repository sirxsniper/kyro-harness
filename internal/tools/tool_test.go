package tools

import "testing"

func TestRegistryRemove(t *testing.T) {
	r := NewRegistry(ReadFile{}, WriteFile{}, Edit{})
	r.Remove("write_file", "no_such_tool")
	if _, ok := r.Get("write_file"); ok {
		t.Fatal("removed")
	}
	all := r.All()
	if len(all) != 2 || all[0].Name() != "read_file" || all[1].Name() != "edit" {
		t.Fatalf("the rest keep their order: %v", all)
	}
}
