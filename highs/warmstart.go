package highs

import (
	"fmt"
	"math"
	"runtime"

	"github.com/bububa/highsgo/internal/abi"
)

// SetSolution supplies an initial primal and/or dual solution to warm-start
// subsequent solves (for example, feeding an incumbent solution into a MILP or
// starting an LP). Any nil slice in in is omitted (passed as NULL to HiGHS).
func (m *Model) SetSolution(in SolutionInput) error {
	if in.ColValues == nil && in.RowValues == nil && in.ColDuals == nil && in.RowDuals == nil {
		return fmt.Errorf("%w: SetSolution requires at least one non-nil slice", ErrInvalidInput)
	}
	for i, v := range in.ColValues {
		if err := validateFinite(v, fmt.Sprintf("ColValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.RowValues {
		if err := validateFinite(v, fmt.Sprintf("RowValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.ColDuals {
		if err := validateFinite(v, fmt.Sprintf("ColDuals[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.RowDuals {
		if err := validateFinite(v, fmt.Sprintf("RowDuals[%d]", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	if in.ColValues != nil && len(in.ColValues) != numCol {
		return fmt.Errorf("%w: ColValues length (%d) must equal numCol (%d)", ErrInvalidInput, len(in.ColValues), numCol)
	}
	if in.RowValues != nil && len(in.RowValues) != numRow {
		return fmt.Errorf("%w: RowValues length (%d) must equal numRow (%d)", ErrInvalidInput, len(in.RowValues), numRow)
	}
	if in.ColDuals != nil && len(in.ColDuals) != numCol {
		return fmt.Errorf("%w: ColDuals length (%d) must equal numCol (%d)", ErrInvalidInput, len(in.ColDuals), numCol)
	}
	if in.RowDuals != nil && len(in.RowDuals) != numRow {
		return fmt.Errorf("%w: RowDuals length (%d) must equal numRow (%d)", ErrInvalidInput, len(in.RowDuals), numRow)
	}

	var colVal, rowVal, colDual, rowDual []float64
	if len(in.ColValues) > 0 {
		colVal = append([]float64(nil), in.ColValues...)
	}
	if len(in.RowValues) > 0 {
		rowVal = append([]float64(nil), in.RowValues...)
	}
	if len(in.ColDuals) > 0 {
		colDual = append([]float64(nil), in.ColDuals...)
	}
	if len(in.RowDuals) > 0 {
		rowDual = append([]float64(nil), in.RowDuals...)
	}

	// Note: Highs_setSolution expects (col_value, row_value, col_dual, row_dual).
	rc := m.api.SetSolution(
		m.handle,
		float64SlicePtr(colVal),
		float64SlicePtr(rowVal),
		float64SlicePtr(colDual),
		float64SlicePtr(rowDual),
	)
	runtime.KeepAlive(colVal)
	runtime.KeepAlive(rowVal)
	runtime.KeepAlive(colDual)
	runtime.KeepAlive(rowDual)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setSolution failed", ErrNativeCall)
	}
	return nil
}

// SetSparseSolution supplies a partial primal warm-start solution for a subset
// of variables. HiGHS attempts to repair/complete unspecified variables when
// solving a MIP. Duplicate variables in entries return ErrInvalidInput.
func (m *Model) SetSparseSolution(entries ...VarValue) error {
	if len(entries) > math.MaxInt32 {
		return fmt.Errorf("%w: too many sparse solution entries (%d)", ErrInvalidInput, len(entries))
	}
	for i, e := range entries {
		if err := validateFinite(e.Value, fmt.Sprintf("entries[%d].Value", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(entries) == 0 {
		return nil
	}

	numCol := m.api.GetNumCol(m.handle)
	seen := make(map[Var]struct{}, len(entries))
	indices := make([]abi.HighsInt, len(entries))
	values := make([]float64, len(entries))
	for i, e := range entries {
		if e.Var < 0 || abi.HighsInt(e.Var) >= numCol {
			return fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, e.Var, numCol)
		}
		if _, dup := seen[e.Var]; dup {
			return fmt.Errorf("%w: duplicate variable %d in SetSparseSolution", ErrInvalidInput, e.Var)
		}
		seen[e.Var] = struct{}{}
		indices[i] = abi.HighsInt(e.Var)
		values[i] = e.Value
	}

	rc := m.api.SetSparseSolution(m.handle, abi.HighsInt(len(entries)), &indices[0], &values[0])
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setSparseSolution failed", ErrNativeCall)
	}
	return nil
}

// Basis returns a Go-owned copy of the current LP simplex basis.
// If no valid basis exists (for example, before solving or on an infeasible
// model), Basis returns an error wrapping ErrNativeCall.
func (m *Model) Basis() (*Basis, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	colBuf := make([]abi.HighsInt, numCol)
	rowBuf := make([]abi.HighsInt, numRow)

	rc := m.api.GetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getBasis failed (no valid basis available)", ErrNativeCall)
	}

	colStatus := make([]BasisStatus, numCol)
	for i, st := range colBuf {
		colStatus[i] = basisStatusFromABI(st)
	}
	rowStatus := make([]BasisStatus, numRow)
	for i, st := range rowBuf {
		rowStatus[i] = basisStatusFromABI(st)
	}

	return &Basis{
		ColStatus: colStatus,
		RowStatus: rowStatus,
	}, nil
}

// SetBasis installs a simplex basis to warm-start a subsequent LP solve.
func (m *Model) SetBasis(b *Basis) error {
	if b == nil {
		return fmt.Errorf("%w: nil Basis", ErrInvalidInput)
	}

	colBuf := make([]abi.HighsInt, len(b.ColStatus))
	for i, st := range b.ColStatus {
		v, ok := st.toABI()
		if !ok {
			return fmt.Errorf("%w: ColStatus[%d] invalid BasisStatus %v", ErrInvalidInput, i, st)
		}
		colBuf[i] = v
	}
	rowBuf := make([]abi.HighsInt, len(b.RowStatus))
	for i, st := range b.RowStatus {
		v, ok := st.toABI()
		if !ok {
			return fmt.Errorf("%w: RowStatus[%d] invalid BasisStatus %v", ErrInvalidInput, i, st)
		}
		rowBuf[i] = v
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	if len(colBuf) != numCol {
		return fmt.Errorf("%w: ColStatus length (%d) must equal numCol (%d)", ErrInvalidInput, len(colBuf), numCol)
	}
	if len(rowBuf) != numRow {
		return fmt.Errorf("%w: RowStatus length (%d) must equal numRow (%d)", ErrInvalidInput, len(rowBuf), numRow)
	}

	rc := m.api.SetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setBasis failed", ErrNativeCall)
	}
	return nil
}

// SetLogicalBasis resets the model to a logical (all-slack) starting basis.
func (m *Model) SetLogicalBasis() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.SetLogicalBasis(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setLogicalBasis failed", ErrNativeCall)
	}
	return nil
}
