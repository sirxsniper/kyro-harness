package tools

import "testing"

// Go keeps every callback a program makes and stops it after about two
// thousand: a window search uses the one it made once, however many
// searches there are (a shot that waits for a window searches every 300
// ms).
func TestWindowSearchesReuseOneCallback(t *testing.T) {
	for i := 0; i < 2500; i++ {
		if h, _ := largestWindow(map[int]bool{-1: true}, ""); h != 0 {
			t.Fatal("no process has the number -1")
		}
	}
}
