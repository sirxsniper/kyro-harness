package kv

import (
	"reflect"
	"testing"
)

func TestBenchParse(t *testing.T) {
	cases := []struct {
		in   string
		want map[string]string
	}{
		{"a = 1; b=2 ", map[string]string{"a": "1", "b": "2"}},
		{"a=1; ;b=2", map[string]string{"a": "1", "b": "2"}},
		{"name = Ann Lee ;x=", map[string]string{"name": "Ann Lee", "x": ""}},
		{"  k\t=\tv  ", map[string]string{"k": "v"}},
		{"", map[string]string{}},
		{" ; ;", map[string]string{}},
		{"url=a=b", map[string]string{"url": "a=b"}},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"=1", " = 1", "a=1;novalue", "a=1; =2"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
}
