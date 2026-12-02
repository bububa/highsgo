//go:build !darwin && !linux && !freebsd && !netbsd && !openbsd && !windows

package abi

import (
	"fmt"
	"runtime"
)

// ValidateLibraryPath fails closed on unsupported operating systems.
func ValidateLibraryPath(string) (string, error) {
	return "", fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, runtime.GOOS, runtime.GOARCH)
}
