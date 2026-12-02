//go:build !darwin && !linux && !windows

package highs

func platformEnvLibraryDirs() []string    { return nil }
func platformSystemLibraryDirs() []string { return nil }
