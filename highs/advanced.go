package highs

import (
	"fmt"
	"math"
	"runtime"
	"slices"

	"github.com/bububa/highsgo/internal/abi"
)

// Ranging computes sensitivity analysis (cost and bound up/down intervals) for
// a solved LP with an optimal basic feasible solution.
func (m *Model) Ranging() (*RangingResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	newBound := func(n int) RangingBound {
		return RangingBound{
			Value:     make([]float64, n),
			Objective: make([]float64, n),
			InVar:     make([]int32, n),
			OutVar:    make([]int32, n),
		}
	}

	res := &RangingResult{
		ColCostUp:    newBound(numCol),
		ColCostDown:  newBound(numCol),
		ColBoundUp:   newBound(numCol),
		ColBoundDown: newBound(numCol),
		RowBoundUp:   newBound(numRow),
		RowBoundDown: newBound(numRow),
	}

	rc := m.api.GetRanging(
		m.handle,
		float64SlicePtr(res.ColCostUp.Value), float64SlicePtr(res.ColCostUp.Objective),
		int32SlicePtr(res.ColCostUp.InVar), int32SlicePtr(res.ColCostUp.OutVar),
		float64SlicePtr(res.ColCostDown.Value), float64SlicePtr(res.ColCostDown.Objective),
		int32SlicePtr(res.ColCostDown.InVar), int32SlicePtr(res.ColCostDown.OutVar),
		float64SlicePtr(res.ColBoundUp.Value), float64SlicePtr(res.ColBoundUp.Objective),
		int32SlicePtr(res.ColBoundUp.InVar), int32SlicePtr(res.ColBoundUp.OutVar),
		float64SlicePtr(res.ColBoundDown.Value), float64SlicePtr(res.ColBoundDown.Objective),
		int32SlicePtr(res.ColBoundDown.InVar), int32SlicePtr(res.ColBoundDown.OutVar),
		float64SlicePtr(res.RowBoundUp.Value), float64SlicePtr(res.RowBoundUp.Objective),
		int32SlicePtr(res.RowBoundUp.InVar), int32SlicePtr(res.RowBoundUp.OutVar),
		float64SlicePtr(res.RowBoundDown.Value), float64SlicePtr(res.RowBoundDown.Objective),
		int32SlicePtr(res.RowBoundDown.InVar), int32SlicePtr(res.RowBoundDown.OutVar),
	)
	runtime.KeepAlive(res)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getRanging failed", ErrNativeCall)
	}
	return res, nil
}

// Presolve runs HiGHS presolve on the current model without solving it.
func (m *Model) Presolve() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.Presolve(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_presolve failed", ErrNativeCall)
	}
	return nil
}

// Postsolve reconstructs a full solution on the original model from a primal
// (and optional dual) solution of the presolved model.
func (m *Model) Postsolve(colValues, colDuals, rowDuals []float64) error {
	for i, v := range colValues {
		if err := validateFinite(v, fmt.Sprintf("colValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range colDuals {
		if err := validateFinite(v, fmt.Sprintf("colDuals[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range rowDuals {
		if err := validateFinite(v, fmt.Sprintf("rowDuals[%d]", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	pCol := int(m.api.GetPresolvedNumCol(m.handle))
	pRow := int(m.api.GetPresolvedNumRow(m.handle))
	if len(colValues) != pCol {
		return fmt.Errorf("%w: colValues length (%d) must equal presolved numCol (%d)", ErrInvalidInput, len(colValues), pCol)
	}
	if colDuals != nil && len(colDuals) != pCol {
		return fmt.Errorf("%w: colDuals length (%d) must equal presolved numCol (%d)", ErrInvalidInput, len(colDuals), pCol)
	}
	if rowDuals != nil && len(rowDuals) != pRow {
		return fmt.Errorf("%w: rowDuals length (%d) must equal presolved numRow (%d)", ErrInvalidInput, len(rowDuals), pRow)
	}

	cv := append([]float64(nil), colValues...)
	var cd, rd []float64
	if colDuals != nil {
		cd = append([]float64(nil), colDuals...)
	}
	if rowDuals != nil {
		rd = append([]float64(nil), rowDuals...)
	}

	rc := m.api.Postsolve(m.handle, float64SlicePtr(cv), float64SlicePtr(cd), float64SlicePtr(rd))
	runtime.KeepAlive(cv)
	runtime.KeepAlive(cd)
	runtime.KeepAlive(rd)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_postsolve failed", ErrNativeCall)
	}
	return nil
}

// Crossover runs simplex crossover from a primal (and optional dual) solution
// to compute a basic feasible solution.
func (m *Model) Crossover(colValues, colDuals, rowDuals []float64) error {
	for i, v := range colValues {
		if err := validateFinite(v, fmt.Sprintf("colValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range colDuals {
		if err := validateFinite(v, fmt.Sprintf("colDuals[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range rowDuals {
		if err := validateFinite(v, fmt.Sprintf("rowDuals[%d]", i)); err != nil {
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
	if len(colValues) != numCol {
		return fmt.Errorf("%w: colValues length (%d) must equal numCol (%d)", ErrInvalidInput, len(colValues), numCol)
	}
	if colDuals != nil && len(colDuals) != numCol {
		return fmt.Errorf("%w: colDuals length (%d) must equal numCol (%d)", ErrInvalidInput, len(colDuals), numCol)
	}
	if rowDuals != nil && len(rowDuals) != numRow {
		return fmt.Errorf("%w: rowDuals length (%d) must equal numRow (%d)", ErrInvalidInput, len(rowDuals), numRow)
	}

	cv := append([]float64(nil), colValues...)
	var cd, rd []float64
	if colDuals != nil {
		cd = append([]float64(nil), colDuals...)
	}
	if rowDuals != nil {
		rd = append([]float64(nil), rowDuals...)
	}

	rc := m.api.Crossover(m.handle, abi.HighsInt(numCol), abi.HighsInt(numRow), float64SlicePtr(cv), float64SlicePtr(cd), float64SlicePtr(rd))
	runtime.KeepAlive(cv)
	runtime.KeepAlive(cd)
	runtime.KeepAlive(rd)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_crossover failed", ErrNativeCall)
	}
	return nil
}

// ScaleVar scales column v by a non-zero finite factor.
func (m *Model) ScaleVar(v Var, factor float64) error {
	if err := validateFinite(factor, "factor"); err != nil {
		return err
	}
	if factor == 0 {
		return fmt.Errorf("%w: scale factor must be non-zero", ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return err
	}
	if rc := m.api.ScaleCol(m.handle, abi.HighsInt(v), factor); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_scaleCol(%d) failed", ErrNativeCall, v)
	}
	return nil
}

// ScaleConstraint scales row c by a non-zero finite factor.
func (m *Model) ScaleConstraint(c Constraint, factor float64) error {
	if err := validateFinite(factor, "factor"); err != nil {
		return err
	}
	if factor == 0 {
		return fmt.Errorf("%w: scale factor must be non-zero", ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateConstraintLocked(c); err != nil {
		return err
	}
	if rc := m.api.ScaleRow(m.handle, abi.HighsInt(c), factor); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_scaleRow(%d) failed", ErrNativeCall, c)
	}
	return nil
}

// ObjectiveSense returns the current optimization sense (Minimize or Maximize).
func (m *Model) ObjectiveSense() (Sense, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SenseUnknown, ErrClosed
	}
	var s abi.HighsInt
	if rc := m.api.GetObjectiveSense(m.handle, &s); rc == abi.StatusError {
		return SenseUnknown, fmt.Errorf("%w: Highs_getObjectiveSense failed", ErrNativeCall)
	}
	return senseFromABI(s), nil
}

// ObjectiveOffset returns the current constant objective offset.
func (m *Model) ObjectiveOffset() (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}
	var off float64
	if rc := m.api.GetObjectiveOffset(m.handle, &off); rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getObjectiveOffset failed", ErrNativeCall)
	}
	return off, nil
}

// VarType returns the integrality type of variable v.
func (m *Model) VarType(v Var) (VarType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Continuous, ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return Continuous, err
	}
	var vt abi.HighsInt
	if rc := m.api.GetColIntegrality(m.handle, abi.HighsInt(v), &vt); rc == abi.StatusError {
		return Continuous, fmt.Errorf("%w: Highs_getColIntegrality(%d) failed", ErrNativeCall, v)
	}
	return varTypeFromABI(vt), nil
}

// Model reads back the full model (LP/MILP/QP including Hessian if present)
// into a Go-owned *ModelSpec using the requested constraint matrix orientation.
func (m *Model) Model(aFmt MatrixFormat) (*ModelSpec, error) {
	abiAFmt, ok := aFmt.toABI()
	if !ok {
		return nil, fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, aFmt)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	numNz := int(m.api.GetNumNz(m.handle))
	qNumNz := int(m.api.GetHessianNumNz(m.handle))

	spec, startLen := allocModelSpec(aFmt, numCol, numRow, numNz)
	var qStarts, qIndices []abi.HighsInt
	var qValues []float64
	if qNumNz > 0 {
		qStarts = make([]abi.HighsInt, numCol)
		qIndices = make([]abi.HighsInt, qNumNz)
		qValues = make([]float64, qNumNz)
	}
	intBuf := make([]abi.HighsInt, numCol)

	var outCol, outRow, outNz, outQNz, outSense abi.HighsInt
	var outOffset float64

	rc := m.api.GetModel(
		m.handle,
		abiAFmt,
		abi.HessianFormatTriangular,
		&outCol, &outRow, &outNz, &outQNz, &outSense, &outOffset,
		float64SlicePtr(spec.ColCosts), float64SlicePtr(spec.ColLowers), float64SlicePtr(spec.ColUppers),
		float64SlicePtr(spec.RowLowers), float64SlicePtr(spec.RowUppers),
		int32SlicePtr(spec.A.Starts), int32SlicePtr(spec.A.Indices), float64SlicePtr(spec.A.Values),
		int32SlicePtr(qStarts), int32SlicePtr(qIndices), float64SlicePtr(qValues),
		int32SlicePtr(intBuf),
	)
	runtime.KeepAlive(spec)
	runtime.KeepAlive(qStarts)
	runtime.KeepAlive(qIndices)
	runtime.KeepAlive(qValues)
	runtime.KeepAlive(intBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getModel failed", ErrNativeCall)
	}

	spec.Sense = senseFromABI(outSense)
	spec.Offset = outOffset
	spec.A.Starts = spec.A.Starts[:min(startLen, len(spec.A.Starts))]
	spec.A.Indices = spec.A.Indices[:min(int(outNz), len(spec.A.Indices))]
	spec.A.Values = spec.A.Values[:min(int(outNz), len(spec.A.Values))]
	spec.Integrality = convertIntegrality(intBuf)
	if outQNz > 0 && len(qValues) > 0 {
		spec.Hessian = &HessianSpec{
			Dim:     int(outCol),
			Format:  HessianFormatTriangular,
			Starts:  qStarts,
			Indices: qIndices[:min(int(outQNz), len(qIndices))],
			Values:  qValues[:min(int(outQNz), len(qValues))],
		}
	}
	return spec, nil
}

// LP reads back the LP/MILP portion of the current model into a Go-owned *ModelSpec.
func (m *Model) LP(aFmt MatrixFormat) (*ModelSpec, error) {
	abiAFmt, ok := aFmt.toABI()
	if !ok {
		return nil, fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, aFmt)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	numNz := int(m.api.GetNumNz(m.handle))
	spec, _ := allocModelSpec(aFmt, numCol, numRow, numNz)
	intBuf := make([]abi.HighsInt, numCol)

	var outCol, outRow, outNz, outSense abi.HighsInt
	var outOffset float64
	rc := m.api.GetLp(
		m.handle,
		abiAFmt,
		&outCol, &outRow, &outNz, &outSense, &outOffset,
		float64SlicePtr(spec.ColCosts), float64SlicePtr(spec.ColLowers), float64SlicePtr(spec.ColUppers),
		float64SlicePtr(spec.RowLowers), float64SlicePtr(spec.RowUppers),
		int32SlicePtr(spec.A.Starts), int32SlicePtr(spec.A.Indices), float64SlicePtr(spec.A.Values),
		int32SlicePtr(intBuf),
	)
	runtime.KeepAlive(spec)
	runtime.KeepAlive(intBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getLp failed", ErrNativeCall)
	}
	spec.Sense = senseFromABI(outSense)
	spec.Offset = outOffset
	spec.Integrality = convertIntegrality(intBuf)
	return spec, nil
}

// PresolvedLP reads back the presolved LP/MILP into a Go-owned *ModelSpec.
// Call Presolve() or Solve() before calling PresolvedLP().
func (m *Model) PresolvedLP(aFmt MatrixFormat) (*ModelSpec, error) {
	abiAFmt, ok := aFmt.toABI()
	if !ok {
		return nil, fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, aFmt)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetPresolvedNumCol(m.handle))
	numRow := int(m.api.GetPresolvedNumRow(m.handle))
	numNz := int(m.api.GetPresolvedNumNz(m.handle))
	spec, _ := allocModelSpec(aFmt, numCol, numRow, numNz)
	intBuf := make([]abi.HighsInt, numCol)

	var outCol, outRow, outNz, outSense abi.HighsInt
	var outOffset float64
	rc := m.api.GetPresolvedLp(
		m.handle,
		abiAFmt,
		&outCol, &outRow, &outNz, &outSense, &outOffset,
		float64SlicePtr(spec.ColCosts), float64SlicePtr(spec.ColLowers), float64SlicePtr(spec.ColUppers),
		float64SlicePtr(spec.RowLowers), float64SlicePtr(spec.RowUppers),
		int32SlicePtr(spec.A.Starts), int32SlicePtr(spec.A.Indices), float64SlicePtr(spec.A.Values),
		int32SlicePtr(intBuf),
	)
	runtime.KeepAlive(spec)
	runtime.KeepAlive(intBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getPresolvedLp failed", ErrNativeCall)
	}
	spec.Sense = senseFromABI(outSense)
	spec.Offset = outOffset
	spec.Integrality = convertIntegrality(intBuf)
	return spec, nil
}

// PresolvedVarName returns the name of column col in the presolved LP.
func (m *Model) PresolvedVarName(col int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}
	numCol := int(m.api.GetPresolvedNumCol(m.handle))
	if col < 0 || col >= numCol {
		return "", fmt.Errorf("%w: presolved column %d out of range [0, %d)", ErrInvalidInput, col, numCol)
	}
	buf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetPresolvedColName(m.handle, abi.HighsInt(col), &buf[0])
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return "", fmt.Errorf("%w: Highs_getPresolvedColName(%d) failed", ErrNativeCall, col)
	}
	return abi.GoStringFromBuffer(buf), nil
}

// PresolvedConstraintName returns the name of row in the presolved LP.
func (m *Model) PresolvedConstraintName(row int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}
	numRow := int(m.api.GetPresolvedNumRow(m.handle))
	if row < 0 || row >= numRow {
		return "", fmt.Errorf("%w: presolved row %d out of range [0, %d)", ErrInvalidInput, row, numRow)
	}
	buf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetPresolvedRowName(m.handle, abi.HighsInt(row), &buf[0])
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return "", fmt.Errorf("%w: Highs_getPresolvedRowName(%d) failed", ErrNativeCall, row)
	}
	return abi.GoStringFromBuffer(buf), nil
}

// FixedLP returns the LP obtained by fixing all non-continuous variables of a
// solved MIP to their incumbent solution values.
func (m *Model) FixedLP(aFmt MatrixFormat) (*ModelSpec, error) {
	abiAFmt, ok := aFmt.toABI()
	if !ok {
		return nil, fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, aFmt)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	numNz := int(m.api.GetNumNz(m.handle))
	spec, _ := allocModelSpec(aFmt, numCol, numRow, numNz)

	var outCol, outRow, outNz, outSense abi.HighsInt
	var outOffset float64
	rc := m.api.GetFixedLp(
		m.handle,
		abiAFmt,
		&outCol, &outRow, &outNz, &outSense, &outOffset,
		float64SlicePtr(spec.ColCosts), float64SlicePtr(spec.ColLowers), float64SlicePtr(spec.ColUppers),
		float64SlicePtr(spec.RowLowers), float64SlicePtr(spec.RowUppers),
		int32SlicePtr(spec.A.Starts), int32SlicePtr(spec.A.Indices), float64SlicePtr(spec.A.Values),
	)
	runtime.KeepAlive(spec)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getFixedLp failed", ErrNativeCall)
	}
	spec.Sense = senseFromABI(outSense)
	spec.Offset = outOffset
	return spec, nil
}

// BasicVariables returns the indices of the variables forming the simplex basis
// matrix B (length numRow). Non-negative entries are column indices; negative
// entries encode slack/row index as (-rowIndex - 1).
func (m *Model) BasicVariables() ([]int32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numRow := int(m.api.GetNumRow(m.handle))
	out := make([]abi.HighsInt, numRow)
	rc := m.api.GetBasicVariables(m.handle, int32SlicePtr(out))
	runtime.KeepAlive(out)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getBasicVariables failed", ErrNativeCall)
	}
	return out, nil
}

// BasisInverseRow returns row `row` of the inverse basis matrix B^{-1}.
func (m *Model) BasisInverseRow(row int) (SparseVector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	if row < 0 || row >= numRow {
		return SparseVector{}, fmt.Errorf("%w: row %d out of range [0, %d)", ErrInvalidInput, row, numRow)
	}

	vec := make([]float64, numRow)
	idx := make([]abi.HighsInt, numRow)
	var numNz abi.HighsInt
	rc := m.api.GetBasisInverseRow(m.handle, abi.HighsInt(row), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getBasisInverseRow(%d) failed", ErrNativeCall, row)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// BasisInverseCol returns column `col` of the inverse basis matrix B^{-1}.
func (m *Model) BasisInverseCol(col int) (SparseVector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	if col < 0 || col >= numRow {
		return SparseVector{}, fmt.Errorf("%w: col %d out of range [0, %d)", ErrInvalidInput, col, numRow)
	}

	vec := make([]float64, numRow)
	idx := make([]abi.HighsInt, numRow)
	var numNz abi.HighsInt
	rc := m.api.GetBasisInverseCol(m.handle, abi.HighsInt(col), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getBasisInverseCol(%d) failed", ErrNativeCall, col)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// BasisSolve solves B * x = rhs (length numRow) using the current simplex basis.
func (m *Model) BasisSolve(rhs []float64) (SparseVector, error) {
	for i, v := range rhs {
		if err := validateFinite(v, fmt.Sprintf("rhs[%d]", i)); err != nil {
			return SparseVector{}, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	if len(rhs) != numRow {
		return SparseVector{}, fmt.Errorf("%w: rhs length (%d) must equal numRow (%d)", ErrInvalidInput, len(rhs), numRow)
	}

	rhsBuf := append([]float64(nil), rhs...)
	vec := make([]float64, numRow)
	idx := make([]abi.HighsInt, numRow)
	var numNz abi.HighsInt
	rc := m.api.GetBasisSolve(m.handle, float64SlicePtr(rhsBuf), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(rhsBuf)
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getBasisSolve failed", ErrNativeCall)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// BasisTransposeSolve solves B^T * x = rhs (length numRow) using the current simplex basis.
func (m *Model) BasisTransposeSolve(rhs []float64) (SparseVector, error) {
	for i, v := range rhs {
		if err := validateFinite(v, fmt.Sprintf("rhs[%d]", i)); err != nil {
			return SparseVector{}, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	if len(rhs) != numRow {
		return SparseVector{}, fmt.Errorf("%w: rhs length (%d) must equal numRow (%d)", ErrInvalidInput, len(rhs), numRow)
	}

	rhsBuf := append([]float64(nil), rhs...)
	vec := make([]float64, numRow)
	idx := make([]abi.HighsInt, numRow)
	var numNz abi.HighsInt
	rc := m.api.GetBasisTransposeSolve(m.handle, float64SlicePtr(rhsBuf), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(rhsBuf)
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getBasisTransposeSolve failed", ErrNativeCall)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// ReducedRow computes row `row` of the simplex tableau B^{-1} * A (length numCol).
func (m *Model) ReducedRow(row int) (SparseVector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	numCol := int(m.api.GetNumCol(m.handle))
	if row < 0 || row >= numRow {
		return SparseVector{}, fmt.Errorf("%w: row %d out of range [0, %d)", ErrInvalidInput, row, numRow)
	}

	vec := make([]float64, numCol)
	idx := make([]abi.HighsInt, numCol)
	var numNz abi.HighsInt
	rc := m.api.GetReducedRow(m.handle, abi.HighsInt(row), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getReducedRow(%d) failed", ErrNativeCall, row)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// ReducedColumn computes column `col` of the simplex tableau B^{-1} * A (length numRow).
func (m *Model) ReducedColumn(col int) (SparseVector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return SparseVector{}, ErrClosed
	}
	numRow := int(m.api.GetNumRow(m.handle))
	numCol := int(m.api.GetNumCol(m.handle))
	if col < 0 || col >= numCol {
		return SparseVector{}, fmt.Errorf("%w: col %d out of range [0, %d)", ErrInvalidInput, col, numCol)
	}

	vec := make([]float64, numRow)
	idx := make([]abi.HighsInt, numRow)
	var numNz abi.HighsInt
	rc := m.api.GetReducedColumn(m.handle, abi.HighsInt(col), float64SlicePtr(vec), &numNz, int32SlicePtr(idx))
	runtime.KeepAlive(vec)
	runtime.KeepAlive(idx)
	if rc == abi.StatusError {
		return SparseVector{}, fmt.Errorf("%w: Highs_getReducedColumn(%d) failed", ErrNativeCall, col)
	}
	return packSparseVector(vec, idx, numNz), nil
}

// VarsByRange returns Go-owned variable attributes and column-wise sparse
// constraint entries for the inclusive variable range [from, to].
func (m *Model) VarsByRange(from, to Var) (*VarsData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	numCol := m.api.GetNumCol(m.handle)
	if from < 0 || to < from || abi.HighsInt(to) >= numCol {
		return nil, fmt.Errorf("%w: variable range [%d, %d] out of bounds [0, %d)", ErrInvalidInput, from, to, numCol)
	}

	count := int(to-from) + 1
	costs := make([]float64, count)
	lowers := make([]float64, count)
	uppers := make([]float64, count)

	var outCol, outNz abi.HighsInt
	rc := m.api.GetColsByRange(
		m.handle, abi.HighsInt(from), abi.HighsInt(to),
		&outCol,
		float64SlicePtr(costs), float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz, nil, nil, nil,
	)
	runtime.KeepAlive(costs)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getColsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}

	nCol := clampCount(outCol, count)
	nNz := clampNonNegative(outNz)
	starts := make([]abi.HighsInt, nCol)
	indices := make([]abi.HighsInt, nNz)
	values := make([]float64, nNz)

	rc = m.api.GetColsByRange(
		m.handle, abi.HighsInt(from), abi.HighsInt(to),
		&outCol,
		float64SlicePtr(costs), float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz,
		int32SlicePtr(starts), int32SlicePtr(indices), float64SlicePtr(values),
	)
	runtime.KeepAlive(costs)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getColsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}

	outVars := make([]Var, nCol)
	for i := 0; i < nCol; i++ {
		outVars[i] = from + Var(i)
	}
	return &VarsData{
		Vars:   outVars,
		Costs:  costs[:nCol],
		Lowers: lowers[:nCol],
		Uppers: uppers[:nCol],
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  starts,
			Indices: indices,
			Values:  values,
		},
	}, nil
}

// VarsBySet returns Go-owned variable attributes and column-wise sparse
// constraint entries for the specified variables.
//
// Input indices are sorted ascending and deduplicated before querying HiGHS;
// VarsData.Vars records the exact sorted variable index for each column entry.
func (m *Model) VarsBySet(vars ...Var) (*VarsData, error) {
	if len(vars) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(vars))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(vars) == 0 {
		return &VarsData{A: SparseMatrix{Format: MatrixFormatColwise}}, nil
	}

	numCol := m.api.GetNumCol(m.handle)
	set := make([]abi.HighsInt, len(vars))
	for i, v := range vars {
		if v < 0 || abi.HighsInt(v) >= numCol {
			return nil, fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, v, numCol)
		}
		set[i] = abi.HighsInt(v)
	}
	slices.Sort(set)
	set = slices.Compact(set)

	count := len(set)
	costs := make([]float64, count)
	lowers := make([]float64, count)
	uppers := make([]float64, count)

	var outCol, outNz abi.HighsInt
	rc := m.api.GetColsBySet(
		m.handle, abi.HighsInt(count), &set[0],
		&outCol,
		float64SlicePtr(costs), float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz, nil, nil, nil,
	)
	runtime.KeepAlive(set)
	runtime.KeepAlive(costs)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getColsBySet failed", ErrNativeCall)
	}

	nCol := clampCount(outCol, count)
	nNz := clampNonNegative(outNz)
	starts := make([]abi.HighsInt, nCol)
	indices := make([]abi.HighsInt, nNz)
	values := make([]float64, nNz)

	rc = m.api.GetColsBySet(
		m.handle, abi.HighsInt(count), &set[0],
		&outCol,
		float64SlicePtr(costs), float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz,
		int32SlicePtr(starts), int32SlicePtr(indices), float64SlicePtr(values),
	)
	runtime.KeepAlive(set)
	runtime.KeepAlive(costs)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getColsBySet failed", ErrNativeCall)
	}

	outVars := make([]Var, nCol)
	for i := 0; i < nCol; i++ {
		outVars[i] = Var(set[i])
	}
	return &VarsData{
		Vars:   outVars,
		Costs:  costs[:nCol],
		Lowers: lowers[:nCol],
		Uppers: uppers[:nCol],
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  starts,
			Indices: indices,
			Values:  values,
		},
	}, nil
}

// ConstraintsByRange returns Go-owned constraint bounds and row-wise sparse
// constraint entries for the inclusive constraint range [from, to].
func (m *Model) ConstraintsByRange(from, to Constraint) (*ConstraintsData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	numRow := m.api.GetNumRow(m.handle)
	if from < 0 || to < from || abi.HighsInt(to) >= numRow {
		return nil, fmt.Errorf("%w: constraint range [%d, %d] out of bounds [0, %d)", ErrInvalidInput, from, to, numRow)
	}

	count := int(to-from) + 1
	lowers := make([]float64, count)
	uppers := make([]float64, count)

	var outRow, outNz abi.HighsInt
	rc := m.api.GetRowsByRange(
		m.handle, abi.HighsInt(from), abi.HighsInt(to),
		&outRow,
		float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz, nil, nil, nil,
	)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getRowsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}

	nRow := clampCount(outRow, count)
	nNz := clampNonNegative(outNz)
	starts := make([]abi.HighsInt, nRow)
	indices := make([]abi.HighsInt, nNz)
	values := make([]float64, nNz)

	rc = m.api.GetRowsByRange(
		m.handle, abi.HighsInt(from), abi.HighsInt(to),
		&outRow,
		float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz,
		int32SlicePtr(starts), int32SlicePtr(indices), float64SlicePtr(values),
	)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getRowsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}

	outRows := make([]Constraint, nRow)
	for i := 0; i < nRow; i++ {
		outRows[i] = from + Constraint(i)
	}
	return &ConstraintsData{
		Constraints: outRows,
		Lowers:      lowers[:nRow],
		Uppers:      uppers[:nRow],
		A: SparseMatrix{
			Format:  MatrixFormatRowwise,
			Starts:  starts,
			Indices: indices,
			Values:  values,
		},
	}, nil
}

// ConstraintsBySet returns Go-owned constraint bounds and row-wise sparse
// constraint entries for the specified constraints.
//
// Input indices are sorted ascending and deduplicated before querying HiGHS;
// ConstraintsData.Constraints records the exact sorted constraint index for each row entry.
func (m *Model) ConstraintsBySet(cs ...Constraint) (*ConstraintsData, error) {
	if len(cs) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: too many constraints (%d)", ErrInvalidInput, len(cs))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(cs) == 0 {
		return &ConstraintsData{A: SparseMatrix{Format: MatrixFormatRowwise}}, nil
	}

	numRow := m.api.GetNumRow(m.handle)
	set := make([]abi.HighsInt, len(cs))
	for i, c := range cs {
		if c < 0 || abi.HighsInt(c) >= numRow {
			return nil, fmt.Errorf("%w: constraint index %d out of range [0, %d)", ErrInvalidInput, c, numRow)
		}
		set[i] = abi.HighsInt(c)
	}
	slices.Sort(set)
	set = slices.Compact(set)

	count := len(set)
	lowers := make([]float64, count)
	uppers := make([]float64, count)

	var outRow, outNz abi.HighsInt
	rc := m.api.GetRowsBySet(
		m.handle, abi.HighsInt(count), &set[0],
		&outRow,
		float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz, nil, nil, nil,
	)
	runtime.KeepAlive(set)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getRowsBySet failed", ErrNativeCall)
	}

	nRow := clampCount(outRow, count)
	nNz := clampNonNegative(outNz)
	starts := make([]abi.HighsInt, nRow)
	indices := make([]abi.HighsInt, nNz)
	values := make([]float64, nNz)

	rc = m.api.GetRowsBySet(
		m.handle, abi.HighsInt(count), &set[0],
		&outRow,
		float64SlicePtr(lowers), float64SlicePtr(uppers),
		&outNz,
		int32SlicePtr(starts), int32SlicePtr(indices), float64SlicePtr(values),
	)
	runtime.KeepAlive(set)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getRowsBySet failed", ErrNativeCall)
	}

	outRows := make([]Constraint, nRow)
	for i := 0; i < nRow; i++ {
		outRows[i] = Constraint(set[i])
	}
	return &ConstraintsData{
		Constraints: outRows,
		Lowers:      lowers[:nRow],
		Uppers:      uppers[:nRow],
		A: SparseMatrix{
			Format:  MatrixFormatRowwise,
			Starts:  starts,
			Indices: indices,
			Values:  values,
		},
	}, nil
}

// InfoType returns the numeric type of a named HiGHS solver info metric.
func (m *Model) InfoType(name string) (InfoType, error) {
	cname, err := validateInfoName(name)
	if err != nil {
		return InfoTypeUnknown, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return InfoTypeUnknown, ErrClosed
	}

	var raw abi.HighsInt
	rc := m.api.GetInfoType(m.handle, &cname[0], &raw)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return InfoTypeUnknown, fmt.Errorf("%w: Highs_getInfoType(%q) failed", ErrNativeCall, name)
	}
	return infoTypeFromABI(raw), nil
}

// InfoInt reads a 32-bit integer HiGHS solver info metric by name
// (for example, "simplex_iteration_count" or "ipm_iteration_count").
func (m *Model) InfoInt(name string) (int, error) {
	cname, err := validateInfoName(name)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var out abi.HighsInt
	rc := m.api.GetIntInfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getIntInfoValue(%q) failed", ErrNativeCall, name)
	}
	return int(out), nil
}

// InfoInt64 reads a 64-bit integer HiGHS solver info metric by name
// (for example, "mip_node_count").
func (m *Model) InfoInt64(name string) (int64, error) {
	cname, err := validateInfoName(name)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var out int64
	rc := m.api.GetInt64InfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getInt64InfoValue(%q) failed", ErrNativeCall, name)
	}
	return out, nil
}

// InfoFloat reads a floating-point HiGHS solver info metric by name
// (for example, "objective_function_value" or "mip_gap").
func (m *Model) InfoFloat(name string) (float64, error) {
	cname, err := validateInfoName(name)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var out float64
	rc := m.api.GetDoubleInfoValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getDoubleInfoValue(%q) failed", ErrNativeCall, name)
	}
	return out, nil
}

// EnsureColwise converts the incumbent constraint matrix to column-wise (CSC)
// storage inside HiGHS if it is not already column-wise.
func (m *Model) EnsureColwise() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.EnsureColwise(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_ensureColwise failed", ErrNativeCall)
	}
	return nil
}

// EnsureRowwise converts the incumbent constraint matrix to row-wise (CSR)
// storage inside HiGHS if it is not already row-wise.
func (m *Model) EnsureRowwise() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.EnsureRowwise(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_ensureRowwise failed", ErrNativeCall)
	}
	return nil
}

func validateInfoName(name string) ([]byte, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: empty info name", ErrInvalidInput)
	}
	cstr, err := abi.CString(name)
	if err != nil {
		return nil, fmt.Errorf("%w: info name %q: %v", ErrInvalidInput, name, err)
	}
	return cstr, nil
}

func clampNonNegative(v abi.HighsInt) int {
	if v < 0 {
		return 0
	}
	return int(v)
}

func clampCount(v abi.HighsInt, maxVal int) int {
	n := clampNonNegative(v)
	if n > maxVal {
		return maxVal
	}
	return n
}

func allocModelSpec(aFmt MatrixFormat, numCol, numRow, numNz int) (*ModelSpec, int) {
	startLen := numCol
	if aFmt == MatrixFormatRowwise {
		startLen = numRow
	}
	return &ModelSpec{
		ColCosts:  make([]float64, numCol),
		ColLowers: make([]float64, numCol),
		ColUppers: make([]float64, numCol),
		RowLowers: make([]float64, numRow),
		RowUppers: make([]float64, numRow),
		A: SparseMatrix{
			Format:  aFmt,
			Starts:  make([]int32, startLen),
			Indices: make([]int32, numNz),
			Values:  make([]float64, numNz),
		},
	}, startLen
}

func convertIntegrality(buf []abi.HighsInt) []VarType {
	if len(buf) == 0 {
		return nil
	}
	hasNonContinuous := false
	out := make([]VarType, len(buf))
	for i, v := range buf {
		vt := varTypeFromABI(v)
		out[i] = vt
		if vt != Continuous {
			hasNonContinuous = true
		}
	}
	if !hasNonContinuous {
		return nil
	}
	return out
}

func packSparseVector(vec []float64, idx []abi.HighsInt, numNz abi.HighsInt) SparseVector {
	n := int(numNz)
	if n < 0 {
		n = 0
	}
	if n > len(idx) {
		n = len(idx)
	}
	var outIdx []int32
	if n > 0 {
		outIdx = append([]int32(nil), idx[:n]...)
	}
	return SparseVector{
		Values:  vec,
		Indices: outIdx,
	}
}
