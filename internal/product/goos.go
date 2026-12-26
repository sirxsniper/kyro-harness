package product

import "runtime"

var (
	isWindows = runtime.GOOS == "windows"
	isDarwin  = runtime.GOOS == "darwin"
)
