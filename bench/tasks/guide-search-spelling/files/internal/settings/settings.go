package settings

import (
	"errors"
	"strconv"
	"strings"
)

// Config is where the relay sends traffic.
type Config struct {
	Host string
	Port int
}

// ParseConfiguration reads "host:port".
func ParseConfiguration(s string) (Config, error) {
	host, port, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || host == "" {
		return Config{}, errors.New("want host:port")
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		return Config{}, errors.New("the port must be a number")
	}
	return Config{Host: host, Port: p}, nil
}
