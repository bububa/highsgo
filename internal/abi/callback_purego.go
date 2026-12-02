//go:build darwin || linux || windows

package abi

import (
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego"
)

// CallbackDataIn mirrors the prefix of C struct HighsCallbackDataIn in
// lp_data/HighsCallbackStruct.h. Its first field is guaranteed by HiGHS to be
// `int user_interrupt`.
type CallbackDataIn struct {
	UserInterrupt int32
}

var (
	interruptCallbackOnce sync.Once
	interruptCallbackPtr  uintptr
	interruptNextID       atomic.Uintptr
	interruptFlags        sync.Map // map[uintptr]*atomic.Bool
)

// InterruptCallbackPtr returns the process-wide C callback function pointer
// used for cooperative solve cancellation. It allocates exactly one purego
// callback slot for the entire lifetime of the process.
func InterruptCallbackPtr() uintptr {
	interruptCallbackOnce.Do(func() {
		interruptCallbackPtr = purego.NewCallback(
			func(callbackType uintptr, message uintptr, dataOut uintptr, dataIn *CallbackDataIn, userData uintptr) uintptr {
				if dataIn == nil || userData == 0 {
					return 0
				}
				if v, ok := interruptFlags.Load(userData); ok {
					if flag, ok := v.(*atomic.Bool); ok && flag.Load() {
						dataIn.UserInterrupt = 1
					}
				}
				return 0
			},
		)
	})
	return interruptCallbackPtr
}

// RegisterInterruptFlag associates a cancellation flag with an opaque non-zero
// uintptr token suitable for passing as user_callback_data to Highs_setCallback.
// Call the returned unregister function once the solve finishes and callbacks
// have been stopped.
func RegisterInterruptFlag(flag *atomic.Bool) (token uintptr, unregister func()) {
	id := interruptNextID.Add(1)
	if id == 0 {
		id = interruptNextID.Add(1)
	}
	interruptFlags.Store(id, flag)
	return id, func() {
		interruptFlags.Delete(id)
	}
}
