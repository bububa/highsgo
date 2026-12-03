//go:build !darwin && !linux && !windows

package abi

import "unsafe"

// CallbackDataIn mirrors the prefix of C struct HighsCallbackDataIn.
type CallbackDataIn struct {
	UserInterrupt int32
}

// CallbackHandler receives dispatched HiGHS callback invocations on the Go side.
type CallbackHandler func(callbackType HighsInt, message string, dataOut unsafe.Pointer, dataIn *CallbackDataIn)

// CallbackTrampolinePtr returns 0 on unsupported platforms.
func CallbackTrampolinePtr() uintptr { return 0 }

// RegisterCallback returns a no-op registration on unsupported platforms.
func RegisterCallback(CallbackHandler) (uintptr, func()) {
	return 0, func() {}
}

// HessianOracleHandler receives dispatched HighsCHessianFunctionType calls.
type HessianOracleHandler func(
	callType HighsInt,
	xNumEntries *HighsInt,
	xIndex *HighsInt,
	xValue *float64,
	hessianXNumEntries *HighsInt,
	hessianXIndex *HighsInt,
	hessianXValue *float64,
) HighsInt

// HessianOracleTrampolinePtr returns 0 on unsupported platforms.
func HessianOracleTrampolinePtr() uintptr { return 0 }

// RegisterHessianOracle returns a no-op registration on unsupported platforms.
func RegisterHessianOracle(HessianOracleHandler) (uintptr, func()) {
	return 0, func() {}
}
