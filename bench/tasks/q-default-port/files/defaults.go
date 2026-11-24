package main

const basePort = 8000

// portOffset moves each environment to its own port.
var portOffset = map[string]int{"dev": 1, "staging": 50, "production": 74}

// defaultEnv is used when APP_ENV is unset or unknown.
const defaultEnv = "production"
