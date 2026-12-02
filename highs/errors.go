package highs

import (
	"errors"

	"github.com/bububa/highsgo/internal/abi"
)

// Sentinel errors returned by package highs. Callers should inspect errors
// using errors.Is.
var (
	// ErrUnsupportedPlatform indicates the current GOOS/GOARCH has not passed
	// native acceptance or has no pinned libhighs artifact.
	ErrUnsupportedPlatform = abi.ErrUnsupportedPlatform
	// ErrUnsafeLibraryPath indicates a candidate shared library path failed
	// path or permission safety checks (relative, NUL, UNC, non-regular, or
	// group/world-writable).
	ErrUnsafeLibraryPath = abi.ErrUnsafeLibraryPath
	// ErrChecksumMismatch indicates a shared library's SHA-256 digest did not
	// match the expected digest, or the expected digest was malformed.
	ErrChecksumMismatch = abi.ErrChecksumMismatch
	// ErrMissingSymbol indicates libhighs did not export a required C symbol.
	ErrMissingSymbol = abi.ErrMissingSymbol
	// ErrVersionMismatch indicates the loaded libhighs version or HighsInt ABI
	// width did not match the pinned ABI.
	ErrVersionMismatch = abi.ErrVersionMismatch
	// ErrLibraryOpen indicates the OS dynamic loader failed to open libhighs.
	ErrLibraryOpen = abi.ErrLibraryOpen

	// ErrLibraryNotFound indicates AutoLoad could not locate a verified libhighs
	// library and downloading was disabled or unavailable.
	ErrLibraryNotFound = errors.New("highs: shared library not found")
	// ErrInvalidInput indicates invalid Go arguments (e.g., nil context, NaN,
	// out-of-range variable index, or invalid option value).
	ErrInvalidInput = errors.New("highs: invalid input")
	// ErrClosed indicates an operation was attempted on a closed Model.
	ErrClosed = errors.New("highs: model is closed")
	// ErrNativeCall indicates an underlying HiGHS C API call returned an error status.
	ErrNativeCall = errors.New("highs: native call failed")
)
