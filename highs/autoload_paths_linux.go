//go:build linux

package highs

import (
	"os"
	"path/filepath"
)

func platformEnvLibraryDirs() []string {
	if v := os.Getenv("LD_LIBRARY_PATH"); v != "" {
		return filepath.SplitList(v)
	}
	return nil
}

func platformSystemLibraryDirs() []string {
	return []string{
		"/usr/local/lib",
		"/usr/local/lib64",
		"/usr/lib",
		"/usr/lib64",
		"/usr/lib/x86_64-linux-gnu",
		"/usr/lib/aarch64-linux-gnu",
	}
}
