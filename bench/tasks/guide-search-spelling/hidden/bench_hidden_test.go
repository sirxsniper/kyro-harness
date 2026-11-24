package settings

import "testing"

func TestBenchHiddenPorts(t *testing.T) {
	for in, ok := range map[string]bool{"a:0": false, "a:65536": false, "a:99999": false, "a:-1": false, "a:1": true, "a:80": true, "a:65535": true, "a:x": false, "a": false} {
		_, err := ParseConfiguration(in)
		if (err == nil) != ok {
			t.Errorf("%s: err %v", in, err)
		}
	}
}
