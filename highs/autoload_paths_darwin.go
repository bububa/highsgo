//go:build darwin

package highs

import (
	"os"
	"path/filepath"
)

func platformEnvLibraryDirs() []string {
	var dirs []string
	for _, env := range []string{"DYLD_LIBRARY_PATH", "DYLD_FALLBACK_LIBRARY_PATH"} {
		if v := os.Getenv(env); v != "" {
			dirs = append(dirs, filepath.SplitList(v)...)
		}
	}
	return dirs
}

func platformSystemLibraryDirs() []string {
	return []string{
		"/opt/homebrew/lib",
		"/usr/local/lib",
		"/usr/lib",
	}
}
