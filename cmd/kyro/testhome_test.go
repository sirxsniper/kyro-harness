//go:build !desktop

package main

import "github.com/sirxsniper/kyro-harness/internal/bg"

// testHome sets up the tests' home folders for the run: Kyro Code's tests
// each set KYRO_HOME themselves, so there is nothing to do here (see
// testhome_desktop_test.go for the desktop build).
func testHome() (done func()) { return func() {} }

// liveCode reports whether a registered Kyro Code process runs (bg.Live):
// the process tests run the Kyro Code program they build (kyroBinary).
func liveCode(e bg.Entry) bool { return bg.Live(e) }
