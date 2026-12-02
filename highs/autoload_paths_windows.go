//go:build windows

package highs

import (
	"os"
	"path/filepath"
)

func platformEnvLibraryDirs() []string {
	if v := os.Getenv("PATH"); v != "" {
		return filepath.SplitList(v)
	}
	return nil
}

func platformSystemLibraryDirs() []string {
	var dirs []string
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		dirs = append(dirs, filepath.Join(sysRoot, "System32"))
	}
	return dirs
}
