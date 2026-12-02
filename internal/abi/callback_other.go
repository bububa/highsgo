//go:build !darwin && !linux && !windows

package abi

import "sync/atomic"

// CallbackDataIn mirrors the prefix of C struct HighsCallbackDataIn.
type CallbackDataIn struct {
	UserInterrupt int32
}

// InterruptCallbackPtr returns 0 on unsupported platforms.
func InterruptCallbackPtr() uintptr { return 0 }

// RegisterInterruptFlag returns a no-op registration on unsupported platforms.
func RegisterInterruptFlag(*atomic.Bool) (uintptr, func()) {
	return 0, func() {}
}
