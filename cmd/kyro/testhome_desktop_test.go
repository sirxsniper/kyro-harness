//go:build desktop

package main

import (
	"os"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// testHome gives the desktop build's tests homes of their own. Built with
// the desktop tag, this program is Kyro Desktop's session core (desktop.go
// sets product.KyroDesktop), whose home is $KYRO_DESKTOP_HOME, else
// %APPDATA%\Kyro Desktop, where its keys go to Windows Credential Manager:
// the tests' t.Setenv("KYRO_HOME", ...) did nothing, so they all shared one
// settings file, and with no KYRO_DESKTOP_HOME they wrote to the real
// folder and key store. For the run Kyro Desktop's home follows KYRO_HOME,
// so each test's folder is its home, as in Kyro Code's tests; a test that
// sets none gets the run's throwaway folder; and no home is the app's own,
// so keys go to that folder's keys.json, never to Credential Manager.
// The standard input and output desktop.go keeps for the window's protocol
// are the tests' again: a test's helper process (another Kyro holding a
// session open) says it is ready on its output and waits on its input.
func testHome() (done func()) {
	dir, err := os.MkdirTemp("", "kyro-desktop-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("KYRO_HOME", dir)
	os.Setenv("KYRO_DESKTOP_HOME", dir)
	id := product.KyroDesktop
	id.HomeEnv = "KYRO_HOME"
	product.Set(id)
	os.Stdin, os.Stdout = protoIn, protoOut
	return func() { os.RemoveAll(dir) }
}

// liveCode reports whether a registered Kyro Code process runs, as Kyro
// Code's bg.Live sees it: the process tests run the Kyro Code program they
// build (kyroBinary), which Kyro Desktop's bg.Live never counts as one of
// its own.
func liveCode(e bg.Entry) bool {
	was := product.Get()
	product.Set(product.KyroCode)
	defer product.Set(was)
	return bg.Live(e)
}
