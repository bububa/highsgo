package abi

import "errors"

// Sentinel errors returned by the ABI loader and platform checks.
var (
	ErrUnsupportedPlatform = errors.New("highs: unsupported platform")
	ErrUnsafeLibraryPath   = errors.New("highs: unsafe library path")
	ErrChecksumMismatch    = errors.New("highs: library checksum mismatch")
	ErrMissingSymbol       = errors.New("highs: missing required symbol")
	ErrVersionMismatch     = errors.New("highs: library version or ABI mismatch")
	ErrLibraryOpen         = errors.New("highs: failed to open shared library")
)
