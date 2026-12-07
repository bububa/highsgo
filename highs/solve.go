package highs

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"github.com/bububa/highsgo/internal/abi"
)

// Solve optimizes the model and returns a Go-owned *Solution snapshot.
//
// Context integration:
//   - A nil ctx returns ErrInvalidInput.
//   - If ctx is already canceled/expired, Solve returns ctx.Err() without
//     entering native code.
//   - If ctx has a deadline, HiGHS's time_limit is tightened to
//     min(configuredTimeLimit, time.Until(deadline)) for this solve and
//     restored afterwards.
//   - If ctx is cancelable (ctx.Done() != nil), cooperative interrupt callbacks
//     are enabled for Simplex, IPM, MIP, and QP solves so cancellation interrupts
//     in-flight solves cleanly.
//
// The returned *Solution is independent of the Model and safe to read after Close().
func (m *Model) Solve(ctx context.Context) (*Solution, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context must not be nil", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Tighten time_limit to context deadline if present, and restore afterwards.
	restoreTimeLimit, err := m.applyContextDeadlineLocked(ctx)
	if err != nil {
		return nil, err
	}
	defer restoreTimeLimit()

	// Reset cumulative run clocks so time_limit applies strictly to this Solve call.
	if m.api.ZeroAllClocks != nil {
		_ = m.api.ZeroAllClocks(m.handle)
	}
	m.savedMIPSolutions = nil

	cleanupCallbacks := m.attachCallbacksLocked(ctx)
	runRC := m.api.Run(m.handle)
	panicVal, panicked := cleanupCallbacks()
	if panicked {
		panic(panicVal)
	}

	sol := m.extractSolutionLocked(runRC)

	if runRC == abi.StatusError {
		return sol, fmt.Errorf("%w: Highs_run failed (model status: %s)", ErrNativeCall, sol.Status)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		switch sol.Status {
		case ModelStatusInterrupt, ModelStatusHighsInterrupt, ModelStatusTimeLimit:
			return sol, ctxErr
		}
	}
	return sol, nil
}

func (m *Model) applyContextDeadlineLocked(ctx context.Context) (func(), error) {
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return func() {}, nil
	}

	remaining := time.Until(deadline)
	if remaining <= 0 {
		if err := ctx.Err(); err != nil {
			return func() {}, err
		}
		return func() {}, context.DeadlineExceeded
	}

	effective := remaining.Seconds()
	if m.hasTimeLimit && m.timeLimit < effective {
		effective = m.timeLimit
	}

	cname, err := abi.CString("time_limit")
	if err != nil {
		return func() {}, err
	}

	prevLimit := m.inf
	if m.hasTimeLimit {
		prevLimit = m.timeLimit
	} else if m.api.GetDoubleOptionValue != nil {
		var cur float64
		if rc := m.api.GetDoubleOptionValue(m.handle, &cname[0], &cur); rc != abi.StatusError {
			prevLimit = cur
		}
	}

	if rc := m.api.SetDoubleOptionValue(m.handle, &cname[0], effective); rc == abi.StatusError {
		runtime.KeepAlive(cname)
		return func() {}, fmt.Errorf("%w: failed to set context deadline time_limit", ErrNativeCall)
	}
	runtime.KeepAlive(cname)

	return func() {
		_ = m.api.SetDoubleOptionValue(m.handle, &cname[0], prevLimit)
		runtime.KeepAlive(cname)
	}, nil
}

func (m *Model) extractSolutionLocked(runRC abi.HighsInt) *Solution {
	status := modelStatusFromABI(m.api.GetModelStatus(m.handle))
	sol := &Solution{
		Status:     status,
		CallStatus: callStatusFromABI(runRC),
		Objective:  m.api.GetObjectiveValue(m.handle),
		Info:       m.extractInfoLocked(),
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	if numCol <= 0 && numRow <= 0 {
		return sol
	}

	// HiGHS v1.16.0 returns kHighsStatusError from Highs_getSolution when no
	// primal solution exists (e.g. infeasible or unbounded models), leaving the
	// output arrays untouched. Only call GetSolution when a primal or dual
	// solution is reported, or accept its error cleanly without exposing zeroed
	// dummy arrays.
	colVal := make([]float64, numCol)
	colDual := make([]float64, numCol)
	rowVal := make([]float64, numRow)
	rowDual := make([]float64, numRow)

	solRC := m.api.GetSolution(
		m.handle,
		float64SlicePtr(colVal),
		float64SlicePtr(colDual),
		float64SlicePtr(rowVal),
		float64SlicePtr(rowDual),
	)
	runtime.KeepAlive(colVal)
	runtime.KeepAlive(colDual)
	runtime.KeepAlive(rowVal)
	runtime.KeepAlive(rowDual)

	if solRC == abi.StatusError {
		return sol
	}

	if sol.Info.PrimalSolutionStatus != SolutionStatusNone {
		sol.ColValues = colVal
		sol.RowValues = rowVal
	}
	if sol.Info.DualSolutionStatus != SolutionStatusNone {
		sol.ColDuals = colDual
		sol.RowDuals = rowDual
	}
	return sol
}

func (m *Model) extractInfoLocked() SolveInfo {
	var info SolveInfo
	if m.api.GetRunTime != nil {
		info.RuntimeSeconds = m.api.GetRunTime(m.handle)
	}
	if v, ok := m.getIntInfoLocked("primal_solution_status"); ok {
		info.PrimalSolutionStatus = solutionStatusFromABI(v)
	}
	if v, ok := m.getIntInfoLocked("dual_solution_status"); ok {
		info.DualSolutionStatus = solutionStatusFromABI(v)
	}
	if v, ok := m.getIntInfoLocked("basis_validity"); ok {
		info.BasisValid = v == abi.BasisValidityValid
	}
	if v, ok := m.getIntInfoLocked("simplex_iteration_count"); ok && v >= 0 {
		info.SimplexIterations = int(v)
	}
	if v, ok := m.getIntInfoLocked("ipm_iteration_count"); ok && v >= 0 {
		info.IPMIterations = int(v)
	}
	if v, ok := m.getInt64InfoLocked("mip_node_count"); ok && v >= 0 {
		info.MIPNodeCount = v
	}
	if v, ok := m.getDoubleInfoLocked("mip_gap"); ok {
		info.MIPGap = v
	}
	if v, ok := m.getDoubleInfoLocked("mip_dual_bound"); ok {
		info.MIPDualBound = v
	}
	return info
}

func (m *Model) getIntInfoLocked(name string) (abi.HighsInt, bool) {
	if m.api.GetIntInfoValue == nil {
		return 0, false
	}
	cname, err := abi.CString(name)
	if err != nil {
		return 0, false
	}
	var out abi.HighsInt
	rc := m.api.GetIntInfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	return out, rc != abi.StatusError
}

func (m *Model) getInt64InfoLocked(name string) (int64, bool) {
	if m.api.GetInt64InfoValue == nil {
		return 0, false
	}
	cname, err := abi.CString(name)
	if err != nil {
		return 0, false
	}
	var out int64
	rc := m.api.GetInt64InfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	return out, rc != abi.StatusError
}

func (m *Model) getDoubleInfoLocked(name string) (float64, bool) {
	if m.api.GetDoubleInfoValue == nil {
		return 0, false
	}
	cname, err := abi.CString(name)
	if err != nil {
		return 0, false
	}
	var out float64
	rc := m.api.GetDoubleInfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	return out, rc != abi.StatusError
}
