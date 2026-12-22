// Package settings holds the limits of the carrier.
package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"parcels/rules"
)

// Default returns the limits of the contract.
func Default() rules.Limits {
	return rules.Limits{MaxGrams: 31500, MaxLength: 1200, Countries: []string{"AT", "BE", "DE", "FR", "NL"}}
}

// Load reads the settings of a file. One that is missing changes nothing.
func Load(name string) (rules.Limits, error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return rules.Limits{}, err
	}
	return Parse(string(b))
}

// Parse reads lines like "max_grams = 20000" over the defaults.
func Parse(text string) (rules.Limits, error) {
	l := Default()
	for i, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		var err error
		switch key {
		case "max_grams":
			l.MaxGrams, err = strconv.Atoi(value)
		case "max_length":
			l.MaxLength, err = strconv.Atoi(value)
		case "countries":
			l.Countries = strings.Fields(value)
		default:
			err = errors.New("no such setting")
		}
		if err != nil {
			return l, fmt.Errorf("line %d: %s: %w", i+1, key, err)
		}
	}
	return l, nil
}
