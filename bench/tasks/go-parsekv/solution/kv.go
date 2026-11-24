package kv

import (
	"fmt"
	"strings"
)

// Parse reads "key=value" pairs separated by semicolons, such as "a=1;b=2".
// Empty pairs are skipped. A pair without "=" or with an empty key is an error.
func Parse(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(s, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("pair %q has no '='", pair)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("pair %q has no key", pair)
		}
		out[k] = strings.TrimSpace(v)
	}
	return out, nil
}
