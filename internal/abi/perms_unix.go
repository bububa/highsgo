//go:build darwin || linux || freebsd || netbsd || openbsd

package abi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ValidateLibraryPath validates that path is an absolute, symlink-resolved,
// regular file that is neither group-writable nor world-writable, and whose
// parent directory chain cannot be tampered with by other users.
func ValidateLibraryPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnsafeLibraryPath)
	}
	if strings.ContainsRune(path, '\x00') {
		return "", fmt.Errorf("%w: path contains NUL byte", ErrUnsafeLibraryPath)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: path must be absolute: %q", ErrUnsafeLibraryPath, path)
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: resolve symlinks for %q: %v", ErrUnsafeLibraryPath, path, err)
	}
	if !filepath.IsAbs(resolved) {
		return "", fmt.Errorf("%w: resolved path is not absolute: %q", ErrUnsafeLibraryPath, resolved)
	}

	info, err := os.Lstat(resolved)
	if err != nil {
		return "", fmt.Errorf("%w: stat %q: %v", ErrUnsafeLibraryPath, resolved, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %q is not a regular file", ErrUnsafeLibraryPath, resolved)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return "", fmt.Errorf("%w: file %q is group- or world-writable (%04o)", ErrUnsafeLibraryPath, resolved, info.Mode().Perm())
	}

	parentDir := filepath.Dir(resolved)
	dir := parentDir
	for {
		dirInfo, err := os.Stat(dir)
		if err != nil {
			return "", fmt.Errorf("%w: stat directory %q: %v", ErrUnsafeLibraryPath, dir, err)
		}
		if !dirInfo.IsDir() {
			return "", fmt.Errorf("%w: %q is not a directory", ErrUnsafeLibraryPath, dir)
		}
		perm := dirInfo.Mode().Perm()
		if perm&0o022 != 0 {
			// The immediate parent directory must never be group- or world-writable.
			// Higher ancestors (such as /tmp with mode 01777) are acceptable only
			// when protected by the sticky bit so non-owners cannot rename subtrees.
			if dir == parentDir || dirInfo.Mode()&os.ModeSticky == 0 {
				return "", fmt.Errorf("%w: directory %q is group- or world-writable (%04o)", ErrUnsafeLibraryPath, dir, perm)
			}
		}
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
		dir = next
	}

	return resolved, nil
}
