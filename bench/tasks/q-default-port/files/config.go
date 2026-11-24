package main

import "strconv"

// listenPort picks the port: the flag, then $PORT, then the environment's default.
func listenPort(env map[string]string, flagPort int) int {
	if flagPort > 0 {
		return flagPort
	}
	if p, err := strconv.Atoi(env["PORT"]); err == nil && p > 0 {
		return p
	}
	name := env["APP_ENV"]
	if _, ok := portOffset[name]; !ok {
		name = defaultEnv
	}
	return basePort + portOffset[name]
}
