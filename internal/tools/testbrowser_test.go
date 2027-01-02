package tools

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// testBrowser is the test program as a browser, for the tests of how a
// browser is watched; KYRO_TEST_FAKE_BROWSER says what it does:
//   - "hand": it starts itself again as "browser", with the same options and
//     none of its handles, and ends at once, as Chrome and Edge do when they
//     start themselves again;
//   - "browser": it writes its process number to KYRO_TEST_FAKE_BROWSER_PID;
//     given --screenshot=, it makes that picture a moment later, writes a
//     console line to its stderr and ends; else it runs until the file
//     KYRO_TEST_FAKE_BROWSER_STOP is there, for a minute at most.
func testBrowser(mode string) int {
	switch mode {
	case "hand":
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Env = append(os.Environ(), "KYRO_TEST_FAKE_BROWSER=browser")
		if cmd.Start() != nil {
			return 2
		}
		return 0
	case "browser":
		if os.WriteFile(os.Getenv("KYRO_TEST_FAKE_BROWSER_PID"), []byte(strconv.Itoa(os.Getpid())), 0o600) != nil {
			return 2
		}
		for _, a := range os.Args[1:] {
			if out, ok := strings.CutPrefix(a, "--screenshot="); ok {
				time.Sleep(300 * time.Millisecond)
				fmt.Fprintln(os.Stderr, `[1:2:0102/101010.000:INFO:CONSOLE(1)] "drawn", source: file:///C:/page.html (1)`)
				f, err := os.Create(out)
				if err != nil {
					return 2
				}
				defer f.Close()
				if png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2))) != nil {
					return 2
				}
				return 0
			}
		}
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(os.Getenv("KYRO_TEST_FAKE_BROWSER_STOP")); err == nil {
				return 0
			}
		}
		return 0
	}
	return 2
}
