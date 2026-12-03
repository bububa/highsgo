package highs

import (
	"context"
	"fmt"
	"runtime"

	"github.com/bububa/highsgo/internal/abi"
)

// IIS computes an Irreducible Infeasibility Subsystem (IIS) for an infeasible
// LP, QP, or MIP relaxation. If the model is feasible or no IIS is found,
// IISResult.IsEmpty() is true.
func (m *Model) IIS() (*IISResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	var iisNumCol, iisNumRow abi.HighsInt
	colIndex := make([]abi.HighsInt, numCol)
	rowIndex := make([]abi.HighsInt, numRow)
	colBound := make([]abi.HighsInt, numCol)
	rowBound := make([]abi.HighsInt, numRow)
	colStatus := make([]abi.HighsInt, numCol)
	rowStatus := make([]abi.HighsInt, numRow)

	rc := m.api.GetIis(
		m.handle,
		&iisNumCol,
		&iisNumRow,
		int32SlicePtr(colIndex),
		int32SlicePtr(rowIndex),
		int32SlicePtr(colBound),
		int32SlicePtr(rowBound),
		int32SlicePtr(colStatus),
		int32SlicePtr(rowStatus),
	)
	runtime.KeepAlive(colIndex)
	runtime.KeepAlive(rowIndex)
	runtime.KeepAlive(colBound)
	runtime.KeepAlive(rowBound)
	runtime.KeepAlive(colStatus)
	runtime.KeepAlive(rowStatus)

	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getIis failed", ErrNativeCall)
	}

	nCol := min(int(iisNumCol), numCol)
	if nCol < 0 {
		nCol = 0
	}
	nRow := min(int(iisNumRow), numRow)
	if nRow < 0 {
		nRow = 0
	}

	res := &IISResult{
		Vars:               make([]IISVar, nCol),
		Constraints:        make([]IISConstraint, nRow),
		VarStatuses:        make([]IISStatus, numCol),
		ConstraintStatuses: make([]IISStatus, numRow),
	}
	for i := 0; i < nCol; i++ {
		res.Vars[i] = IISVar{
			Var:   Var(colIndex[i]),
			Bound: iisBoundFromABI(colBound[i]),
		}
	}
	for i := 0; i < nRow; i++ {
		res.Constraints[i] = IISConstraint{
			Constraint: Constraint(rowIndex[i]),
			Bound:      iisBoundFromABI(rowBound[i]),
		}
	}
	for i := 0; i < numCol; i++ {
		res.VarStatuses[i] = iisStatusFromABI(colStatus[i])
	}
	for i := 0; i < numRow; i++ {
		res.ConstraintStatuses[i] = iisStatusFromABI(rowStatus[i])
	}
	return res, nil
}

// FeasibilityRelaxation solves a weighted minimum-infeasibility relaxation of
// the model according to spec and returns the Go-owned *Solution.
//
// Negative penalty values in spec prohibit violating the corresponding bound or
// RHS; positive values weight the L1 violation penalty; zero permits free
// violation. Note that HiGHS writes the relaxed primal values into the model's
// solution while leaving the original model's ModelStatus unchanged (e.g.,
// ModelStatusInfeasible); callers should check sol.HasPrimalSolution() and
// sol.Value(...). Context deadlines, cooperative cancellation, and user
// callbacks behave identically to Solve(ctx).
func (m *Model) FeasibilityRelaxation(ctx context.Context, spec FeasibilityRelaxationSpec) (*Solution, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context must not be nil", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateFinite(spec.GlobalLowerPenalty, "GlobalLowerPenalty"); err != nil {
		return nil, err
	}
	if err := validateFinite(spec.GlobalUpperPenalty, "GlobalUpperPenalty"); err != nil {
		return nil, err
	}
	if err := validateFinite(spec.GlobalRHSPenalty, "GlobalRHSPenalty"); err != nil {
		return nil, err
	}
	for i, v := range spec.LocalLowerPenalties {
		if err := validateFinite(v, fmt.Sprintf("LocalLowerPenalties[%d]", i)); err != nil {
			return nil, err
		}
	}
	for i, v := range spec.LocalUpperPenalties {
		if err := validateFinite(v, fmt.Sprintf("LocalUpperPenalties[%d]", i)); err != nil {
			return nil, err
		}
	}
	for i, v := range spec.LocalRHSPenalties {
		if err := validateFinite(v, fmt.Sprintf("LocalRHSPenalties[%d]", i)); err != nil {
			return nil, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	if spec.LocalLowerPenalties != nil && len(spec.LocalLowerPenalties) != numCol {
		return nil, fmt.Errorf("%w: LocalLowerPenalties length (%d) must equal numCol (%d)", ErrInvalidInput, len(spec.LocalLowerPenalties), numCol)
	}
	if spec.LocalUpperPenalties != nil && len(spec.LocalUpperPenalties) != numCol {
		return nil, fmt.Errorf("%w: LocalUpperPenalties length (%d) must equal numCol (%d)", ErrInvalidInput, len(spec.LocalUpperPenalties), numCol)
	}
	if spec.LocalRHSPenalties != nil && len(spec.LocalRHSPenalties) != numRow {
		return nil, fmt.Errorf("%w: LocalRHSPenalties length (%d) must equal numRow (%d)", ErrInvalidInput, len(spec.LocalRHSPenalties), numRow)
	}

	restoreTimeLimit, err := m.applyContextDeadlineLocked(ctx)
	if err != nil {
		return nil, err
	}
	defer restoreTimeLimit()

	if m.api.ZeroAllClocks != nil {
		_ = m.api.ZeroAllClocks(m.handle)
	}

	var localLo, localHi, localRHS []float64
	if len(spec.LocalLowerPenalties) > 0 {
		localLo = append([]float64(nil), spec.LocalLowerPenalties...)
	}
	if len(spec.LocalUpperPenalties) > 0 {
		localHi = append([]float64(nil), spec.LocalUpperPenalties...)
	}
	if len(spec.LocalRHSPenalties) > 0 {
		localRHS = append([]float64(nil), spec.LocalRHSPenalties...)
	}

	cleanupCallbacks := m.attachCallbacksLocked(ctx)
	rc := m.api.FeasibilityRelaxation(
		m.handle,
		spec.GlobalLowerPenalty,
		spec.GlobalUpperPenalty,
		spec.GlobalRHSPenalty,
		float64SlicePtr(localLo),
		float64SlicePtr(localHi),
		float64SlicePtr(localRHS),
	)
	runtime.KeepAlive(localLo)
	runtime.KeepAlive(localHi)
	runtime.KeepAlive(localRHS)
	panicVal, panicked := cleanupCallbacks()
	if panicked {
		panic(panicVal)
	}

	sol := m.extractSolutionLocked(rc)
	if rc == abi.StatusError {
		return sol, fmt.Errorf("%w: Highs_feasibilityRelaxation failed (model status: %s)", ErrNativeCall, sol.Status)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		switch sol.Status {
		case ModelStatusInterrupt, ModelStatusHighsInterrupt, ModelStatusTimeLimit:
			return sol, ctxErr
		}
	}
	return sol, nil
}

// PrimalRay returns a primal unboundedness certificate ray (length numCol) if
// one exists. When no primal ray exists, returns (nil, false, nil).
func (m *Model) PrimalRay() ([]float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	buf := make([]float64, numCol)
	var hasRay abi.HighsInt
	rc := m.api.GetPrimalRay(m.handle, &hasRay, float64SlicePtr(buf))
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return nil, false, fmt.Errorf("%w: Highs_getPrimalRay failed", ErrNativeCall)
	}
	if hasRay == 0 {
		return nil, false, nil
	}
	return buf, true, nil
}

// DualRay returns a dual ray certificate of primal infeasibility (length
// numRow) if one exists. When no dual ray exists, returns (nil, false, nil).
func (m *Model) DualRay() ([]float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, ErrClosed
	}

	numRow := int(m.api.GetNumRow(m.handle))
	buf := make([]float64, numRow)
	var hasRay abi.HighsInt
	rc := m.api.GetDualRay(m.handle, &hasRay, float64SlicePtr(buf))
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return nil, false, fmt.Errorf("%w: Highs_getDualRay failed", ErrNativeCall)
	}
	if hasRay == 0 {
		return nil, false, nil
	}
	return buf, true, nil
}

// DualUnboundednessDirection returns a dual unboundedness direction vector
// (length numCol) certifying primal infeasibility if one exists. When absent,
// returns (nil, false, nil).
func (m *Model) DualUnboundednessDirection() ([]float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	buf := make([]float64, numCol)
	var hasDir abi.HighsInt
	rc := m.api.GetDualUnboundednessDirection(m.handle, &hasDir, float64SlicePtr(buf))
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return nil, false, fmt.Errorf("%w: Highs_getDualUnboundednessDirection failed", ErrNativeCall)
	}
	if hasDir == 0 {
		return nil, false, nil
	}
	return buf, true, nil
}
