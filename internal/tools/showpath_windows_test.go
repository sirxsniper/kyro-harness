package tools

import "testing"

// On Windows a path outside the project is shown with forward slashes and
// the home folder as ~, whichever slashes and letter case the call used.
func TestShowPathWindows(t *testing.T) {
	t.Setenv("USERPROFILE", `C:\Users\dan`)
	root := `D:\test`
	cases := []struct{ in, want string }{
		{`D:\test\src\sim.js`, "src/sim.js"},
		{`D:/test/src/sim.js`, "src/sim.js"},
		{`C:\Users\dan\.kyro\tmp\a\probe-sim.js`, "~/.kyro/tmp/a/probe-sim.js"},
		{`C:/Users/dan/.kyro/tmp/a/probe-sim.js`, "~/.kyro/tmp/a/probe-sim.js"},
		{`c:\users\dan\.kyro\probe.js`, "~/.kyro/probe.js"},
		{`E:\data\x.csv`, "E:/data/x.csv"},
	}
	for _, c := range cases {
		if got := ShowPath(root, c.in); got != c.want {
			t.Errorf("ShowPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
