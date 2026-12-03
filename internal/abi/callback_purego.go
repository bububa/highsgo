//go:build darwin || linux || windows

package abi

import (
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// CallbackDataIn mirrors the prefix of C struct HighsCallbackDataIn in
// lp_data/HighsCallbackStruct.h. Its first field is guaranteed by HiGHS to be
// `int user_interrupt`.
type CallbackDataIn struct {
	UserInterrupt int32
}

// CallbackHandler receives dispatched HiGHS callback invocations on the Go side.
// dataOut and dataIn are borrowed C pointers valid ONLY for the duration of the call.
type CallbackHandler func(callbackType HighsInt, message string, dataOut unsafe.Pointer, dataIn *CallbackDataIn)

var (
	callbackOnce     sync.Once
	callbackPtr      uintptr
	callbackNextID   atomic.Uintptr
	callbackHandlers sync.Map // map[uintptr]CallbackHandler
)

// CallbackTrampolinePtr returns the single process-wide C callback function
// pointer used for both cooperative cancellation and user callbacks. It
// allocates exactly one purego callback slot for the entire lifetime of the process.
func CallbackTrampolinePtr() uintptr {
	callbackOnce.Do(func() {
		callbackPtr = purego.NewCallback(
			func(callbackType uintptr, message *byte, dataOut unsafe.Pointer, dataIn *CallbackDataIn, userData uintptr) uintptr {
				if userData == 0 {
					return 0
				}
				if v, ok := callbackHandlers.Load(userData); ok {
					if fn, ok := v.(CallbackHandler); ok && fn != nil {
						fn(HighsInt(callbackType), GoString(message), dataOut, dataIn)
					}
				}
				return 0
			},
		)
	})
	return callbackPtr
}

// RegisterCallback associates fn with an opaque non-zero uintptr token suitable
// for passing as user_callback_data to Highs_setCallback. Call the returned
// unregister function once the solve finishes and callbacks have been stopped.
func RegisterCallback(fn CallbackHandler) (token uintptr, unregister func()) {
	id := callbackNextID.Add(1)
	if id == 0 {
		id = callbackNextID.Add(1)
	}
	callbackHandlers.Store(id, fn)
	return id, func() {
		callbackHandlers.Delete(id)
	}
}
