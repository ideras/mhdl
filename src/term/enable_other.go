//go:build !windows

package term

import "os"

// enable readies a terminal for colors: on Unix there is nothing to do.
func enable(*os.File) bool { return true }
