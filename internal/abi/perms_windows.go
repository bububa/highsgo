//go:build windows

package abi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ValidateLibraryPath validates that path is a local absolute regular file on
// Windows, rejecting NUL bytes, relative paths, and UNC/device paths.
func ValidateLibraryPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnsafeLibraryPath)
	}
	if strings.ContainsRune(path, '\x00') {
		return "", fmt.Errorf("%w: path contains NUL byte", ErrUnsafeLibraryPath)
	}
	if isWindowsUNCPath(path) {
		return "", fmt.Errorf("%w: UNC or device path is not allowed: %q", ErrUnsafeLibraryPath, path)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: path must be absolute: %q", ErrUnsafeLibraryPath, path)
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: resolve symlinks for %q: %v", ErrUnsafeLibraryPath, path, err)
	}
	if isWindowsUNCPath(resolved) {
		return "", fmt.Errorf("%w: resolved path is UNC or device path: %q", ErrUnsafeLibraryPath, resolved)
	}
	if !filepath.IsAbs(resolved) {
		return "", fmt.Errorf("%w: resolved path is not absolute: %q", ErrUnsafeLibraryPath, resolved)
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("%w: stat %q: %v", ErrUnsafeLibraryPath, resolved, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %q is not a regular file", ErrUnsafeLibraryPath, resolved)
	}
	return resolved, nil
}
