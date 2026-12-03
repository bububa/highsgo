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

// HessianOracleHandler receives dispatched HighsCHessianFunctionType calls.
// All pointers are borrowed from C and valid only for the duration of the call.
type HessianOracleHandler func(
	callType HighsInt,
	xNumEntries *HighsInt,
	xIndex *HighsInt,
	xValue *float64,
	hessianXNumEntries *HighsInt,
	hessianXIndex *HighsInt,
	hessianXValue *float64,
) HighsInt

var (
	hessianOracleOnce     sync.Once
	hessianOraclePtr      uintptr
	hessianOracleNextID   atomic.Uintptr
	hessianOracleHandlers sync.Map // map[uintptr]HessianOracleHandler
)

// HessianOracleTrampolinePtr returns the single process-wide C function pointer
// used for Highs_passHessianOracle. It allocates exactly one purego callback
// slot for the entire lifetime of the process.
func HessianOracleTrampolinePtr() uintptr {
	hessianOracleOnce.Do(func() {
		hessianOraclePtr = purego.NewCallback(
			func(
				callType uintptr,
				xNumEntries *HighsInt,
				xIndex *HighsInt,
				xValue *float64,
				hessianXNumEntries *HighsInt,
				hessianXIndex *HighsInt,
				hessianXValue *float64,
				oracleData uintptr,
			) uintptr {
				errStatus := StatusError
				errCode := uintptr(uint32(errStatus))
				if oracleData == 0 {
					return errCode
				}
				if v, ok := hessianOracleHandlers.Load(oracleData); ok {
					if fn, ok := v.(HessianOracleHandler); ok && fn != nil {
						rc := fn(HighsInt(callType), xNumEntries, xIndex, xValue, hessianXNumEntries, hessianXIndex, hessianXValue)
						return uintptr(uint32(rc))
					}
				}
				return errCode
			},
		)
	})
	return hessianOraclePtr
}

// RegisterHessianOracle associates fn with an opaque non-zero uintptr token
// suitable for passing as oracle_data to Highs_passHessianOracle.
func RegisterHessianOracle(fn HessianOracleHandler) (token uintptr, unregister func()) {
	id := hessianOracleNextID.Add(1)
	if id == 0 {
		id = hessianOracleNextID.Add(1)
	}
	hessianOracleHandlers.Store(id, fn)
	return id, func() {
		hessianOracleHandlers.Delete(id)
	}
}
