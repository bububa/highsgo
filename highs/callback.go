package highs

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/bububa/highsgo/internal/abi"
)

var interruptCallbackTypes = [...]abi.HighsInt{
	abi.CallbackSimplexInterrupt,
	abi.CallbackIpmInterrupt,
	abi.CallbackMipInterrupt,
	abi.CallbackQpInterrupt,
	abi.CallbackPdlpInterrupt,
}

// Pre-allocated NUL-terminated callback data-out item names so callback
// invocations perform zero C-string allocations.
var (
	cbItemLogType               = []byte(abi.CallbackDataOutLogType + "\x00")
	cbItemRunningTime           = []byte(abi.CallbackDataOutRunningTime + "\x00")
	cbItemSimplexIterationCount = []byte(abi.CallbackDataOutSimplexIterationCount + "\x00")
	cbItemIpmIterationCount     = []byte(abi.CallbackDataOutIpmIterationCount + "\x00")
	cbItemPdlpIterationCount    = []byte(abi.CallbackDataOutPdlpIterationCount + "\x00")
	cbItemQpasmIterationCount   = []byte(abi.CallbackDataOutQpasmIterationCount + "\x00")
	cbItemObjectiveValue        = []byte(abi.CallbackDataOutObjectiveValue + "\x00")
	cbItemMipNodeCount          = []byte(abi.CallbackDataOutMipNodeCount + "\x00")
	cbItemMipTotalLpIterations  = []byte(abi.CallbackDataOutMipTotalLpIterations + "\x00")
	cbItemMipPrimalBound        = []byte(abi.CallbackDataOutMipPrimalBound + "\x00")
	cbItemMipDualBound          = []byte(abi.CallbackDataOutMipDualBound + "\x00")
	cbItemMipGap                = []byte(abi.CallbackDataOutMipGap + "\x00")
	cbItemMipSolution           = []byte(abi.CallbackDataOutMipSolution + "\x00")
	cbItemCutpoolNumCol         = []byte(abi.CallbackDataOutCutpoolNumCol + "\x00")
	cbItemCutpoolNumCut         = []byte(abi.CallbackDataOutCutpoolNumCut + "\x00")
	cbItemCutpoolNumNz          = []byte(abi.CallbackDataOutCutpoolNumNz + "\x00")
	cbItemCutpoolStart          = []byte(abi.CallbackDataOutCutpoolStart + "\x00")
	cbItemCutpoolIndex          = []byte(abi.CallbackDataOutCutpoolIndex + "\x00")
	cbItemCutpoolValue          = []byte(abi.CallbackDataOutCutpoolValue + "\x00")
	cbItemCutpoolLower          = []byte(abi.CallbackDataOutCutpoolLower + "\x00")
	cbItemCutpoolUpper          = []byte(abi.CallbackDataOutCutpoolUpper + "\x00")
	cbItemQpSolution            = []byte(abi.CallbackDataOutQpSolution + "\x00")
)

// SetCallback registers a Go callback to receive the requested HiGHS callback
// events during subsequent Solve or FeasibilityRelaxation calls.
//
// SetCallback does not implicitly modify solver options. In particular, HiGHS
// suppresses CallbackLogging whenever output_flag is false (the default on
// NewModel). To stream logs to CallbackLogging without printing to stdout,
// explicitly set output_flag=true and log_to_console=false.
//
// If fn panics during a solve, the panic is recovered at the FFI boundary,
// HiGHS is interrupted cleanly, callbacks are torn down, and the panic is
// re-raised on the Go side once the native call unwinds safely.
func (m *Model) SetCallback(fn CallbackFunc, types ...CallbackType) error {
	if fn == nil {
		return fmt.Errorf("%w: callback function must not be nil (use ClearCallback to remove)", ErrInvalidInput)
	}
	if len(types) == 0 {
		return fmt.Errorf("%w: at least one CallbackType is required", ErrInvalidInput)
	}

	seen := make(map[CallbackType]struct{}, len(types))
	dedup := make([]CallbackType, 0, len(types))
	for _, ct := range types {
		if _, ok := ct.toABI(); !ok {
			return fmt.Errorf("%w: invalid CallbackType %v", ErrInvalidInput, ct)
		}
		if _, dup := seen[ct]; dup {
			continue
		}
		seen[ct] = struct{}{}
		dedup = append(dedup, ct)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	m.userCallback = fn
	m.userCallbackTypes = dedup
	return nil
}

// ClearCallback removes any user callback previously registered with SetCallback.
func (m *Model) ClearCallback() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	m.userCallback = nil
	m.userCallbackTypes = nil
	return nil
}

// CallbackAction provides scoped solver interactions inside a CallbackFunc.
// Methods return ErrClosed if invoked after the callback returns.
type CallbackAction struct {
	mu              sync.Mutex
	active          bool
	forbidInterrupt bool
	api             *abi.API
	dataIn          *abi.CallbackDataIn
	numCol          int
}

func (a *CallbackAction) invalidate() {
	a.mu.Lock()
	a.active = false
	a.dataIn = nil
	a.mu.Unlock()
}

// Interrupt requests HiGHS to terminate the current solve cleanly.
// Note: HiGHS forbids interrupting inside CallbackMipGetCutPool, where this
// method is a safe no-op.
func (a *CallbackAction) Interrupt() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.active || a.dataIn == nil || a.forbidInterrupt {
		return
	}
	a.dataIn.UserInterrupt = 1
}

// SetSolution supplies a full primal candidate solution (length numCol) inside
// a valid callback (such as CallbackMipUserSolution).
func (a *CallbackAction) SetSolution(values []float64) error {
	if a == nil {
		return ErrClosed
	}
	for i, v := range values {
		if err := validateFinite(v, fmt.Sprintf("values[%d]", i)); err != nil {
			return err
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.active || a.dataIn == nil {
		return ErrClosed
	}
	if len(values) != a.numCol {
		return fmt.Errorf("%w: callback solution length (%d) must equal numCol (%d)", ErrInvalidInput, len(values), a.numCol)
	}
	if a.api == nil || a.api.SetCallbackSolution == nil {
		return fmt.Errorf("%w: SetCallbackSolution unavailable", ErrNativeCall)
	}

	buf := append([]float64(nil), values...)
	rc := a.api.SetCallbackSolution(a.dataIn, abi.HighsInt(len(buf)), float64SlicePtr(buf))
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setCallbackSolution failed", ErrNativeCall)
	}
	return nil
}

// SetSparseSolution supplies a partial primal candidate solution inside a valid
// callback. Duplicate variables return ErrInvalidInput.
func (a *CallbackAction) SetSparseSolution(entries ...VarValue) error {
	if a == nil {
		return ErrClosed
	}
	if len(entries) > math.MaxInt32 {
		return fmt.Errorf("%w: too many sparse solution entries (%d)", ErrInvalidInput, len(entries))
	}
	for i, e := range entries {
		if err := validateFinite(e.Value, fmt.Sprintf("entries[%d].Value", i)); err != nil {
			return err
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.active || a.dataIn == nil {
		return ErrClosed
	}
	if len(entries) == 0 {
		return nil
	}
	if a.api == nil || a.api.SetCallbackSparseSolution == nil {
		return fmt.Errorf("%w: SetCallbackSparseSolution unavailable", ErrNativeCall)
	}

	seen := make(map[Var]struct{}, len(entries))
	idx := make([]abi.HighsInt, len(entries))
	val := make([]float64, len(entries))
	for i, e := range entries {
		if e.Var < 0 || int(e.Var) >= a.numCol {
			return fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, e.Var, a.numCol)
		}
		if _, dup := seen[e.Var]; dup {
			return fmt.Errorf("%w: duplicate variable %d in SetSparseSolution", ErrInvalidInput, e.Var)
		}
		seen[e.Var] = struct{}{}
		idx[i] = abi.HighsInt(e.Var)
		val[i] = e.Value
	}

	rc := a.api.SetCallbackSparseSolution(a.dataIn, abi.HighsInt(len(entries)), &idx[0], &val[0])
	runtime.KeepAlive(idx)
	runtime.KeepAlive(val)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setCallbackSparseSolution failed", ErrNativeCall)
	}
	return nil
}

// RepairSolution asks HiGHS to repair a partial user solution supplied inside
// the current callback into a feasible primal solution.
func (a *CallbackAction) RepairSolution() error {
	if a == nil {
		return ErrClosed
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.active || a.dataIn == nil {
		return ErrClosed
	}
	if a.api == nil || a.api.RepairCallbackSolution == nil {
		return fmt.Errorf("%w: RepairCallbackSolution unavailable", ErrNativeCall)
	}
	if rc := a.api.RepairCallbackSolution(a.dataIn); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_repairCallbackSolution failed", ErrNativeCall)
	}
	return nil
}

// attachCallbacksLocked wires ctx.Done() cooperative cancellation and any
// user-registered CallbackFunc through the single process-wide purego callback
// trampoline.
//
// The returned cleanup function MUST be invoked before releasing m.mu. It
// stops all started callbacks, detaches Highs_setCallback, synchronously joins
// the context watcher goroutine (no deadline), unregisters the callback token,
// and reports any recovered user-callback panic so the caller can re-panic
// safely in Go after FFI unwind.
func (m *Model) attachCallbacksLocked(ctx context.Context) func() (any, bool) {
	needCancel := ctx.Done() != nil
	userFn := m.userCallback
	userTypes := m.userCallbackTypes
	poolMode := m.mipPoolMode
	poolMax := m.mipPoolMax
	needPool := poolMode != MIPSolutionPoolOff

	if (!needCancel && userFn == nil && !needPool) || m.api == nil || m.api.SetCallback == nil || m.api.StartCallback == nil || m.api.StopCallback == nil {
		return func() (any, bool) { return nil, false }
	}

	cbPtr := abi.CallbackTrampolinePtr()
	if cbPtr == 0 {
		return func() (any, bool) { return nil, false }
	}

	numCol := int(m.api.GetNumCol(m.handle))
	userSubscribed := make(map[abi.HighsInt]bool, len(userTypes))
	toStartSet := make(map[abi.HighsInt]bool, len(interruptCallbackTypes)+len(userTypes)+1)
	var toStart []abi.HighsInt

	if needCancel {
		for _, ct := range interruptCallbackTypes {
			if !toStartSet[ct] {
				toStartSet[ct] = true
				toStart = append(toStart, ct)
			}
		}
	}
	var poolCBType abi.HighsInt = -1
	if needPool {
		switch poolMode {
		case MIPSolutionPoolImproving:
			poolCBType = abi.CallbackMipImprovingSolution
		case MIPSolutionPoolAllFeasible:
			poolCBType = abi.CallbackMipSolution
		}
		if poolCBType >= 0 && !toStartSet[poolCBType] {
			toStartSet[poolCBType] = true
			toStart = append(toStart, poolCBType)
		}
	}
	if userFn != nil {
		for _, ct := range userTypes {
			if abiCT, ok := ct.toABI(); ok {
				userSubscribed[abiCT] = true
				if !toStartSet[abiCT] {
					toStartSet[abiCT] = true
					toStart = append(toStart, abiCT)
				}
			}
		}
	}

	var cancelled atomic.Bool
	var panicMu sync.Mutex
	var recoveredPanic any
	var hasPanic atomic.Bool
	var poolMu sync.Mutex
	var pool []SavedMIPSolution

	handler := func(cbType abi.HighsInt, message string, dataOut unsafe.Pointer, dataIn *abi.CallbackDataIn) {
		allowInterrupt := cbType != abi.CallbackMipGetCutPool && cbType != abi.CallbackMipSolution
		if (cancelled.Load() || hasPanic.Load()) && dataIn != nil {
			if allowInterrupt {
				dataIn.UserInterrupt = 1
			}
			if hasPanic.Load() {
				return
			}
		}

		wantPool := needPool && cbType == poolCBType
		wantUser := userFn != nil && userSubscribed[cbType]
		if !wantPool && !wantUser {
			return
		}

		event := extractCallbackEvent(m.api, cbType, message, dataOut, numCol)
		if wantPool && len(event.MIPSolution) > 0 {
			rec := SavedMIPSolution{
				Objective:      event.Objective,
				ColValues:      append([]float64(nil), event.MIPSolution...),
				RunningTime:    event.RunningTime,
				MIPNodeCount:   event.MIPNodeCount,
				MIPPrimalBound: event.MIPPrimalBound,
				MIPDualBound:   event.MIPDualBound,
				MIPGap:         event.MIPGap,
			}
			poolMu.Lock()
			if poolMax > 0 && len(pool) >= poolMax {
				copy(pool, pool[1:])
				pool[len(pool)-1] = rec
			} else {
				pool = append(pool, rec)
			}
			poolMu.Unlock()
		}
		if !wantUser {
			return
		}

		action := &CallbackAction{
			active:          true,
			forbidInterrupt: !allowInterrupt,
			api:             m.api,
			dataIn:          dataIn,
			numCol:          numCol,
		}
		defer action.invalidate()

		defer func() {
			if r := recover(); r != nil {
				if dataIn != nil && allowInterrupt {
					dataIn.UserInterrupt = 1
				}
				panicMu.Lock()
				if !hasPanic.Load() {
					recoveredPanic = r
					hasPanic.Store(true)
				}
				panicMu.Unlock()
			}
		}()

		userFn(event, action)
	}

	token, unregister := abi.RegisterCallback(handler)
	if rc := m.api.SetCallback(m.handle, cbPtr, token); rc == abi.StatusError {
		unregister()
		return func() (any, bool) { return nil, false }
	}

	started := make([]abi.HighsInt, 0, len(toStart))
	for _, ct := range toStart {
		if rc := m.api.StartCallback(m.handle, ct); rc != abi.StatusError {
			started = append(started, ct)
		}
	}

	var stopWatch chan struct{}
	var watchDone chan struct{}
	if needCancel {
		stopWatch = make(chan struct{})
		watchDone = make(chan struct{})
		go func() {
			defer close(watchDone)
			select {
			case <-ctx.Done():
				cancelled.Store(true)
			case <-stopWatch:
			}
		}()
	}

	return func() (any, bool) {
		for _, ct := range started {
			_ = m.api.StopCallback(m.handle, ct)
		}
		_ = m.api.SetCallback(m.handle, 0, 0)
		if stopWatch != nil {
			close(stopWatch)
			<-watchDone
		}
		unregister()
		if needPool {
			poolMu.Lock()
			m.savedMIPSolutions = pool
			poolMu.Unlock()
		}
		if hasPanic.Load() {
			panicMu.Lock()
			v := recoveredPanic
			panicMu.Unlock()
			return v, true
		}
		return nil, false
	}
}

func extractCallbackEvent(api *abi.API, cbType abi.HighsInt, message string, dataOut unsafe.Pointer, numCol int) CallbackEvent {
	ev := CallbackEvent{
		Type:    callbackTypeFromABI(cbType),
		Message: message,
	}
	if dataOut == nil || api == nil || api.GetCallbackDataOutItem == nil {
		return ev
	}

	if p := api.GetCallbackDataOutItem(dataOut, &cbItemLogType[0]); p != nil {
		ev.LogType = int(*(*int32)(p))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemRunningTime[0]); p != nil {
		ev.RunningTime = *(*float64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemSimplexIterationCount[0]); p != nil {
		ev.SimplexIterations = int(*(*abi.HighsInt)(p))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemIpmIterationCount[0]); p != nil {
		ev.IPMIterations = int(*(*abi.HighsInt)(p))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemPdlpIterationCount[0]); p != nil {
		ev.PDLPIterations = int(*(*abi.HighsInt)(p))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemQpasmIterationCount[0]); p != nil {
		ev.QPASMIterations = int(*(*abi.HighsInt)(p))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemObjectiveValue[0]); p != nil {
		ev.Objective = *(*float64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipNodeCount[0]); p != nil {
		ev.MIPNodeCount = *(*int64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipTotalLpIterations[0]); p != nil {
		ev.MIPTotalLPIterations = *(*int64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipPrimalBound[0]); p != nil {
		ev.MIPPrimalBound = *(*float64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipDualBound[0]); p != nil {
		ev.MIPDualBound = *(*float64)(p)
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipGap[0]); p != nil {
		ev.MIPGap = *(*float64)(p)
	}
	if numCol > 0 {
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemMipSolution[0]); p != nil {
			src := unsafe.Slice((*float64)(p), numCol)
			ev.MIPSolution = append([]float64(nil), src...)
		}
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemQpSolution[0]); p != nil {
			src := unsafe.Slice((*float64)(p), numCol)
			ev.QPSolution = append([]float64(nil), src...)
		}
	}
	if cbType == abi.CallbackMipGetCutPool {
		ev.CutPool = extractCutPool(api, dataOut)
	}
	return ev
}

func extractCutPool(api *abi.API, dataOut unsafe.Pointer) *CutPool {
	var numCol, numCut, numNz int
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolNumCol[0]); p != nil {
		numCol = max(0, int(*(*abi.HighsInt)(p)))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolNumCut[0]); p != nil {
		numCut = max(0, int(*(*abi.HighsInt)(p)))
	}
	if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolNumNz[0]); p != nil {
		numNz = max(0, int(*(*abi.HighsInt)(p)))
	}

	cp := &CutPool{
		NumCols: numCol,
		NumCuts: numCut,
	}
	if numCut > 0 {
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolStart[0]); p != nil {
			src := unsafe.Slice((*abi.HighsInt)(p), numCut+1)
			cp.Starts = append([]int32(nil), src...)
		}
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolLower[0]); p != nil {
			src := unsafe.Slice((*float64)(p), numCut)
			cp.Lower = append([]float64(nil), src...)
		}
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolUpper[0]); p != nil {
			src := unsafe.Slice((*float64)(p), numCut)
			cp.Upper = append([]float64(nil), src...)
		}
	}
	if numNz > 0 {
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolIndex[0]); p != nil {
			src := unsafe.Slice((*abi.HighsInt)(p), numNz)
			cp.Indices = append([]int32(nil), src...)
		}
		if p := api.GetCallbackDataOutItem(dataOut, &cbItemCutpoolValue[0]); p != nil {
			src := unsafe.Slice((*float64)(p), numNz)
			cp.Values = append([]float64(nil), src...)
		}
	}
	return cp
}
