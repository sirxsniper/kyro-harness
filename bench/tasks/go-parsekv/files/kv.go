package kv

import (
	"fmt"
	"strings"
)

// Parse reads "key=value" pairs separated by semicolons, such as "a=1;b=2".
// Empty pairs are skipped. A pair without "=" is an error.
func Parse(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(s, ";") {
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("pair %q has no '='", pair)
		}
		out[k] = v
	}
	return out, nil
}
