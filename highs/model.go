package highs

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/bububa/highsgo/internal/abi"
)

// Model owns an isolated native HiGHS solver instance.
//
// All methods on a single Model are serialized internally by a mutex; separate
// Model instances can be built and solved concurrently across goroutines.
//
// Callers must not copy a Model value and must call Close() when done.
type Model struct {
	noCopy noCopy

	mu                      sync.Mutex
	api                     *abi.API
	handle                  uintptr
	closed                  bool
	inf                     float64
	hasTimeLimit            bool
	timeLimit               float64
	userCallback            CallbackFunc
	userCallbackTypes       []CallbackType
	hessianOracleUnregister func()
	mipPoolMode             MIPSolutionPoolMode
	mipPoolMax              int
	savedMIPSolutions       []SavedMIPSolution
}

func (m *Model) clearHessianOracleLocked() {
	if m.hessianOracleUnregister != nil {
		m.hessianOracleUnregister()
		m.hessianOracleUnregister = nil
	}
}

// Close destroys the underlying native HiGHS instance. Close is idempotent.
// Subsequent calls to any other method on the Model return ErrClosed.
func (m *Model) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	if m.handle != 0 && m.api != nil && m.api.Destroy != nil {
		m.api.Destroy(m.handle)
	}
	m.handle = 0
	m.clearHessianOracleLocked()
	m.savedMIPSolutions = nil
	return nil
}

// Infinity returns HiGHS's internal infinity constant for this model.
func (m *Model) Infinity() float64 {
	if m == nil {
		return math.Inf(1)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inf
}

// ClearModel removes all variables and constraints while keeping options intact.
func (m *Model) ClearModel() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ClearModel(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_clearModel failed", ErrNativeCall)
	}
	m.clearHessianOracleLocked()
	m.savedMIPSolutions = nil
	return nil
}

// ClearSolver clears any stored solution state while keeping the model and options.
func (m *Model) ClearSolver() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ClearSolver(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_clearSolver failed", ErrNativeCall)
	}
	m.savedMIPSolutions = nil
	return nil
}

// ReleaseMemory clears the model and solver state and shrinks retained internal
// C++ vectors back to the allocator (while preserving solver options). Useful
// in long-running services that reuse a Model across repeated solves to avoid
// unbounded RSS growth.
func (m *Model) ReleaseMemory() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ReleaseMemory(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_releaseMemory failed", ErrNativeCall)
	}
	m.clearHessianOracleLocked()
	m.savedMIPSolutions = nil
	return nil
}

// SetMIPSolutionPool configures MIP primal solution history collection during
// subsequent Model.Solve calls.
//
// When maxSolutions == 0, all recorded solutions are kept (matching HiGHS C++).
// When maxSolutions > 0, at most the latest maxSolutions entries are retained
// (in MIPSolutionPoolImproving mode, the latest entries are also the best).
func (m *Model) SetMIPSolutionPool(mode MIPSolutionPoolMode, maxSolutions int) error {
	if !mode.valid() {
		return fmt.Errorf("%w: invalid MIPSolutionPoolMode %v", ErrInvalidInput, mode)
	}
	if maxSolutions < 0 {
		return fmt.Errorf("%w: maxSolutions must be >= 0, got %d", ErrInvalidInput, maxSolutions)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	m.mipPoolMode = mode
	m.mipPoolMax = maxSolutions
	return nil
}

// SavedMIPSolutions returns a Go-owned deep copy of MIP primal solutions
// recorded during the most recent Model.Solve call (when enabled via
// WithSaveMIPSolutions, WithMIPSolutionPool, or SetMIPSolutionPool).
func (m *Model) SavedMIPSolutions() ([]SavedMIPSolution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(m.savedMIPSolutions) == 0 {
		return nil, nil
	}
	out := make([]SavedMIPSolution, len(m.savedMIPSolutions))
	for i, s := range m.savedMIPSolutions {
		s.ColValues = append([]float64(nil), s.ColValues...)
		out[i] = s
	}
	return out, nil
}

// NumVars returns the number of columns (variables) currently in the model.
func (m *Model) NumVars() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}
	return int(m.api.GetNumCol(m.handle)), nil
}

// NumConstraints returns the number of rows (constraints) currently in the model.
func (m *Model) NumConstraints() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}
	return int(m.api.GetNumRow(m.handle)), nil
}

// AddVar adds a continuous decision variable with bounds [lower, upper] and
// linear objective coefficient cost. Infinite bounds (±math.Inf) are mapped to
// HiGHS's infinity constant.
func (m *Model) AddVar(lower, upper, cost float64) (Var, error) {
	return m.AddVarSpec(VarSpec{
		Lower: lower,
		Upper: upper,
		Cost:  cost,
		Type:  Continuous,
	})
}

// AddContinuousVar adds a continuous decision variable.
func (m *Model) AddContinuousVar(lower, upper, cost float64) (Var, error) {
	return m.AddVar(lower, upper, cost)
}

// AddIntVar adds an integer decision variable with bounds [lower, upper] and cost.
func (m *Model) AddIntVar(lower, upper, cost float64) (Var, error) {
	return m.AddVarSpec(VarSpec{
		Lower: lower,
		Upper: upper,
		Cost:  cost,
		Type:  Integer,
	})
}

// AddBinaryVar adds a 0-1 integer decision variable with objective coefficient cost.
func (m *Model) AddBinaryVar(cost float64) (Var, error) {
	return m.AddVarSpec(VarSpec{
		Lower: 0,
		Upper: 1,
		Cost:  cost,
		Type:  Integer,
	})
}

// AddVarSpec adds a single decision variable described by spec.
func (m *Model) AddVarSpec(spec VarSpec) (Var, error) {
	if err := validateFinite(spec.Cost, "cost"); err != nil {
		return 0, err
	}
	abiType, ok := spec.Type.toABI()
	if !ok {
		return 0, fmt.Errorf("%w: invalid VarType %v", ErrInvalidInput, spec.Type)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	lo, hi, err := normalizeBounds(spec.Lower, spec.Upper, m.inf)
	if err != nil {
		return 0, err
	}

	colIdx := m.api.GetNumCol(m.handle)
	rc := m.api.AddCol(m.handle, spec.Cost, lo, hi, 0, nil, nil)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_addCol failed", ErrNativeCall)
	}
	if spec.Type != Continuous {
		if rc := m.api.ChangeColIntegrality(m.handle, colIdx, abiType); rc == abi.StatusError {
			return 0, fmt.Errorf("%w: Highs_changeColIntegrality(%d) failed", ErrNativeCall, colIdx)
		}
	}
	return Var(colIdx), nil
}

// AddVars adds multiple decision variables described by specs in order.
func (m *Model) AddVars(specs ...VarSpec) ([]Var, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	if len(specs) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(specs))
	}

	abiTypes := make([]abi.HighsInt, len(specs))
	hasNonContinuous := false
	for i, s := range specs {
		if err := validateFinite(s.Cost, "cost"); err != nil {
			return nil, fmt.Errorf("var %d: %w", i, err)
		}
		at, ok := s.Type.toABI()
		if !ok {
			return nil, fmt.Errorf("%w: var %d invalid VarType %v", ErrInvalidInput, i, s.Type)
		}
		abiTypes[i] = at
		if s.Type != Continuous {
			hasNonContinuous = true
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	n := len(specs)
	costs := make([]float64, n)
	lowers := make([]float64, n)
	uppers := make([]float64, n)
	starts := make([]abi.HighsInt, n)
	for i, s := range specs {
		lo, hi, err := normalizeBounds(s.Lower, s.Upper, m.inf)
		if err != nil {
			return nil, fmt.Errorf("var %d: %w", i, err)
		}
		costs[i] = s.Cost
		lowers[i] = lo
		uppers[i] = hi
	}

	baseIdx := m.api.GetNumCol(m.handle)
	rc := m.api.AddCols(m.handle, abi.HighsInt(n), &costs[0], &lowers[0], &uppers[0], 0, &starts[0], nil, nil)
	runtime.KeepAlive(costs)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_addCols failed", ErrNativeCall)
	}

	vars := make([]Var, n)
	for i := 0; i < n; i++ {
		col := baseIdx + abi.HighsInt(i)
		vars[i] = Var(col)
		if hasNonContinuous && specs[i].Type != Continuous {
			if rc := m.api.ChangeColIntegrality(m.handle, col, abiTypes[i]); rc == abi.StatusError {
				return nil, fmt.Errorf("%w: Highs_changeColIntegrality(%d) failed", ErrNativeCall, col)
			}
		}
	}
	return vars, nil
}

// SetVarType changes the integrality type of variable v.
func (m *Model) SetVarType(v Var, typ VarType) error {
	abiType, ok := typ.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid VarType %v", ErrInvalidInput, typ)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return err
	}
	if rc := m.api.ChangeColIntegrality(m.handle, abi.HighsInt(v), abiType); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColIntegrality(%d) failed", ErrNativeCall, v)
	}
	return nil
}

// SetVarCost changes the objective coefficient of variable v.
func (m *Model) SetVarCost(v Var, cost float64) error {
	if err := validateFinite(cost, "cost"); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return err
	}
	if rc := m.api.ChangeColCost(m.handle, abi.HighsInt(v), cost); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColCost(%d) failed", ErrNativeCall, v)
	}
	return nil
}

// SetVarBounds changes the lower and upper bounds of variable v.
func (m *Model) SetVarBounds(v Var, lower, upper float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return err
	}
	lo, hi, err := normalizeBounds(lower, upper, m.inf)
	if err != nil {
		return err
	}
	if rc := m.api.ChangeColBounds(m.handle, abi.HighsInt(v), lo, hi); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColBounds(%d) failed", ErrNativeCall, v)
	}
	return nil
}

// SetVarsCost updates objective coefficients for a set of variables in one call.
func (m *Model) SetVarsCost(vars []Var, costs []float64) error {
	if len(vars) != len(costs) {
		return fmt.Errorf("%w: vars length (%d) != costs length (%d)", ErrInvalidInput, len(vars), len(costs))
	}
	if len(vars) > math.MaxInt32 {
		return fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(vars))
	}
	for i, c := range costs {
		if err := validateFinite(c, fmt.Sprintf("costs[%d]", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(vars) == 0 {
		return nil
	}

	set, err := m.validateUniqueVarSetLocked(vars)
	if err != nil {
		return err
	}
	costBuf := append([]float64(nil), costs...)
	rc := m.api.ChangeColsCostBySet(m.handle, abi.HighsInt(len(set)), &set[0], &costBuf[0])
	runtime.KeepAlive(set)
	runtime.KeepAlive(costBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColsCostBySet failed", ErrNativeCall)
	}
	return nil
}

// SetVarsBounds updates lower and upper bounds for a set of variables in one call.
func (m *Model) SetVarsBounds(vars []Var, lowers, uppers []float64) error {
	if len(vars) != len(lowers) || len(vars) != len(uppers) {
		return fmt.Errorf("%w: vars (%d), lowers (%d), and uppers (%d) must have equal length",
			ErrInvalidInput, len(vars), len(lowers), len(uppers))
	}
	if len(vars) > math.MaxInt32 {
		return fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(vars))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(vars) == 0 {
		return nil
	}

	set, err := m.validateUniqueVarSetLocked(vars)
	if err != nil {
		return err
	}
	loBuf := make([]float64, len(vars))
	hiBuf := make([]float64, len(vars))
	for i := range vars {
		lo, hi, err := normalizeBounds(lowers[i], uppers[i], m.inf)
		if err != nil {
			return fmt.Errorf("var[%d]: %w", i, err)
		}
		loBuf[i] = lo
		hiBuf[i] = hi
	}

	rc := m.api.ChangeColsBoundsBySet(m.handle, abi.HighsInt(len(set)), &set[0], &loBuf[0], &hiBuf[0])
	runtime.KeepAlive(set)
	runtime.KeepAlive(loBuf)
	runtime.KeepAlive(hiBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColsBoundsBySet failed", ErrNativeCall)
	}
	return nil
}

// SetVarsType updates the integrality type for a set of variables in one call.
func (m *Model) SetVarsType(vars []Var, types []VarType) error {
	if len(vars) != len(types) {
		return fmt.Errorf("%w: vars length (%d) != types length (%d)", ErrInvalidInput, len(vars), len(types))
	}
	if len(vars) > math.MaxInt32 {
		return fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(vars))
	}
	abiTypes := make([]abi.HighsInt, len(types))
	for i, vt := range types {
		at, ok := vt.toABI()
		if !ok {
			return fmt.Errorf("%w: types[%d] invalid VarType %v", ErrInvalidInput, i, vt)
		}
		abiTypes[i] = at
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(vars) == 0 {
		return nil
	}

	set, err := m.validateUniqueVarSetLocked(vars)
	if err != nil {
		return err
	}
	rc := m.api.ChangeColsIntegralityBySet(m.handle, abi.HighsInt(len(set)), &set[0], &abiTypes[0])
	runtime.KeepAlive(set)
	runtime.KeepAlive(abiTypes)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeColsIntegralityBySet failed", ErrNativeCall)
	}
	return nil
}

// ClearIntegrality relaxes all variables to Continuous (converting a MILP to its LP relaxation).
func (m *Model) ClearIntegrality() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ClearIntegrality(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_clearIntegrality failed", ErrNativeCall)
	}
	return nil
}

// DeleteVarsByRange deletes the inclusive range [from, to] of variables.
// Remaining variables with indices > to are shifted down to remain contiguous.
func (m *Model) DeleteVarsByRange(from, to Var) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	numCol := m.api.GetNumCol(m.handle)
	if from < 0 || to < from || abi.HighsInt(to) >= numCol {
		return fmt.Errorf("%w: variable range [%d, %d] out of bounds [0, %d)", ErrInvalidInput, from, to, numCol)
	}
	if rc := m.api.DeleteColsByRange(m.handle, abi.HighsInt(from), abi.HighsInt(to)); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_deleteColsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}
	return nil
}

// DeleteVars deletes the specified variables. Duplicate entries are deduplicated.
// Remaining variables after deleted indices are shifted down to remain contiguous.
func (m *Model) DeleteVars(vars ...Var) error {
	if len(vars) > math.MaxInt32 {
		return fmt.Errorf("%w: too many variables (%d)", ErrInvalidInput, len(vars))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(vars) == 0 {
		return nil
	}

	numCol := m.api.GetNumCol(m.handle)
	set := make([]abi.HighsInt, len(vars))
	for i, v := range vars {
		if v < 0 || abi.HighsInt(v) >= numCol {
			return fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, v, numCol)
		}
		set[i] = abi.HighsInt(v)
	}
	slices.Sort(set)
	set = slices.Compact(set)

	rc := m.api.DeleteColsBySet(m.handle, abi.HighsInt(len(set)), &set[0])
	runtime.KeepAlive(set)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_deleteColsBySet failed", ErrNativeCall)
	}
	return nil
}

// AddConstraints adds multiple linear constraints in a single native Highs_addRows call.
// Duplicate variables within any constraint's Terms are merged deterministically.
func (m *Model) AddConstraints(specs ...ConstraintSpec) ([]Constraint, error) {
	if len(specs) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: too many constraints (%d)", ErrInvalidInput, len(specs))
	}
	for i, s := range specs {
		for j, t := range s.Terms {
			if err := validateFinite(t.Coeff, fmt.Sprintf("specs[%d].Terms[%d].Coeff", i, j)); err != nil {
				return nil, err
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(specs) == 0 {
		return nil, nil
	}

	numCol := m.api.GetNumCol(m.handle)
	n := len(specs)
	lowers := make([]float64, n)
	uppers := make([]float64, n)
	starts := make([]abi.HighsInt, n)
	var indices []abi.HighsInt
	var values []float64

	for i, s := range specs {
		lo, hi, err := normalizeBounds(s.Lower, s.Upper, m.inf)
		if err != nil {
			return nil, fmt.Errorf("constraint %d: %w", i, err)
		}
		lowers[i] = lo
		uppers[i] = hi
		if len(indices) > math.MaxInt32 {
			return nil, fmt.Errorf("%w: total nonzeros exceed int32 limit", ErrInvalidInput)
		}
		starts[i] = abi.HighsInt(len(indices))

		rowIdx, rowVal, err := mergeTerms(s.Terms, numCol)
		if err != nil {
			return nil, fmt.Errorf("constraint %d: %w", i, err)
		}
		indices = append(indices, rowIdx...)
		values = append(values, rowVal...)
	}
	if len(indices) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: total nonzeros (%d) exceed int32 limit", ErrInvalidInput, len(indices))
	}

	baseRow := m.api.GetNumRow(m.handle)
	rc := m.api.AddRows(
		m.handle,
		abi.HighsInt(n),
		&lowers[0],
		&uppers[0],
		abi.HighsInt(len(indices)),
		&starts[0],
		int32SlicePtr(indices),
		float64SlicePtr(values),
	)
	runtime.KeepAlive(lowers)
	runtime.KeepAlive(uppers)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_addRows failed", ErrNativeCall)
	}

	out := make([]Constraint, n)
	for i := 0; i < n; i++ {
		out[i] = Constraint(baseRow + abi.HighsInt(i))
	}
	return out, nil
}

// AddConstraint adds a linear constraint: lower <= sum(term.Coeff * term.Var) <= upper.
//
// Duplicate variables within terms are merged deterministically by summing their
// coefficients (cancelling terms that sum to 0) before calling HiGHS.
func (m *Model) AddConstraint(lower, upper float64, terms ...Term) (Constraint, error) {
	for i, t := range terms {
		if err := validateFinite(t.Coeff, fmt.Sprintf("term[%d].Coeff", i)); err != nil {
			return 0, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	lo, hi, err := normalizeBounds(lower, upper, m.inf)
	if err != nil {
		return 0, err
	}

	numCol := m.api.GetNumCol(m.handle)
	indices, values, err := mergeTerms(terms, numCol)
	if err != nil {
		return 0, err
	}

	rowIdx := m.api.GetNumRow(m.handle)
	var idxPtr *abi.HighsInt
	var valPtr *float64
	if len(indices) > 0 {
		idxPtr = &indices[0]
		valPtr = &values[0]
	}

	rc := m.api.AddRow(m.handle, lo, hi, abi.HighsInt(len(indices)), idxPtr, valPtr)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_addRow failed", ErrNativeCall)
	}
	return Constraint(rowIdx), nil
}

// AddEQ adds an equality constraint: sum(terms) == rhs.
func (m *Model) AddEQ(rhs float64, terms ...Term) (Constraint, error) {
	if err := validateFinite(rhs, "rhs"); err != nil {
		return 0, err
	}
	return m.AddConstraint(rhs, rhs, terms...)
}

// AddLE adds an upper-bounded constraint: sum(terms) <= rhs.
func (m *Model) AddLE(rhs float64, terms ...Term) (Constraint, error) {
	if err := validateFinite(rhs, "rhs"); err != nil {
		return 0, err
	}
	return m.AddConstraint(math.Inf(-1), rhs, terms...)
}

// AddGE adds a lower-bounded constraint: sum(terms) >= lhs.
func (m *Model) AddGE(lhs float64, terms ...Term) (Constraint, error) {
	if err := validateFinite(lhs, "lhs"); err != nil {
		return 0, err
	}
	return m.AddConstraint(lhs, math.Inf(1), terms...)
}

// SetConstraintBounds updates the lower and upper bounds of constraint c.
func (m *Model) SetConstraintBounds(c Constraint, lower, upper float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateConstraintLocked(c); err != nil {
		return err
	}
	lo, hi, err := normalizeBounds(lower, upper, m.inf)
	if err != nil {
		return err
	}
	if rc := m.api.ChangeRowBounds(m.handle, abi.HighsInt(c), lo, hi); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeRowBounds(%d) failed", ErrNativeCall, c)
	}
	return nil
}

// SetConstraintsBounds updates lower and upper bounds for a set of constraints in one call.
func (m *Model) SetConstraintsBounds(cs []Constraint, lowers, uppers []float64) error {
	if len(cs) != len(lowers) || len(cs) != len(uppers) {
		return fmt.Errorf("%w: constraints (%d), lowers (%d), and uppers (%d) must have equal length",
			ErrInvalidInput, len(cs), len(lowers), len(uppers))
	}
	if len(cs) > math.MaxInt32 {
		return fmt.Errorf("%w: too many constraints (%d)", ErrInvalidInput, len(cs))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(cs) == 0 {
		return nil
	}

	numRow := m.api.GetNumRow(m.handle)
	seen := make(map[Constraint]struct{}, len(cs))
	set := make([]abi.HighsInt, len(cs))
	loBuf := make([]float64, len(cs))
	hiBuf := make([]float64, len(cs))
	for i, c := range cs {
		if c < 0 || abi.HighsInt(c) >= numRow {
			return fmt.Errorf("%w: constraint index %d out of range [0, %d)", ErrInvalidInput, c, numRow)
		}
		if _, dup := seen[c]; dup {
			return fmt.Errorf("%w: duplicate constraint %d in SetConstraintsBounds", ErrInvalidInput, c)
		}
		seen[c] = struct{}{}
		lo, hi, err := normalizeBounds(lowers[i], uppers[i], m.inf)
		if err != nil {
			return fmt.Errorf("constraint[%d]: %w", i, err)
		}
		set[i] = abi.HighsInt(c)
		loBuf[i] = lo
		hiBuf[i] = hi
	}

	rc := m.api.ChangeRowsBoundsBySet(m.handle, abi.HighsInt(len(set)), &set[0], &loBuf[0], &hiBuf[0])
	runtime.KeepAlive(set)
	runtime.KeepAlive(loBuf)
	runtime.KeepAlive(hiBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeRowsBoundsBySet failed", ErrNativeCall)
	}
	return nil
}

// DeleteConstraintsByRange deletes the inclusive range [from, to] of constraints.
// Remaining constraints with indices > to are shifted down to remain contiguous.
func (m *Model) DeleteConstraintsByRange(from, to Constraint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	numRow := m.api.GetNumRow(m.handle)
	if from < 0 || to < from || abi.HighsInt(to) >= numRow {
		return fmt.Errorf("%w: constraint range [%d, %d] out of bounds [0, %d)", ErrInvalidInput, from, to, numRow)
	}
	if rc := m.api.DeleteRowsByRange(m.handle, abi.HighsInt(from), abi.HighsInt(to)); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_deleteRowsByRange(%d, %d) failed", ErrNativeCall, from, to)
	}
	return nil
}

// DeleteConstraints deletes the specified constraints. Duplicate entries are deduplicated.
// Remaining constraints after deleted indices are shifted down to remain contiguous.
func (m *Model) DeleteConstraints(cs ...Constraint) error {
	if len(cs) > math.MaxInt32 {
		return fmt.Errorf("%w: too many constraints (%d)", ErrInvalidInput, len(cs))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(cs) == 0 {
		return nil
	}

	numRow := m.api.GetNumRow(m.handle)
	set := make([]abi.HighsInt, len(cs))
	for i, c := range cs {
		if c < 0 || abi.HighsInt(c) >= numRow {
			return fmt.Errorf("%w: constraint index %d out of range [0, %d)", ErrInvalidInput, c, numRow)
		}
		set[i] = abi.HighsInt(c)
	}
	slices.Sort(set)
	set = slices.Compact(set)

	rc := m.api.DeleteRowsBySet(m.handle, abi.HighsInt(len(set)), &set[0])
	runtime.KeepAlive(set)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_deleteRowsBySet failed", ErrNativeCall)
	}
	return nil
}

// SetCoeff updates the coefficient of variable v in constraint c.
func (m *Model) SetCoeff(c Constraint, v Var, value float64) error {
	if err := validateFinite(value, "value"); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := m.validateConstraintLocked(c); err != nil {
		return err
	}
	if err := m.validateVarLocked(v); err != nil {
		return err
	}
	if rc := m.api.ChangeCoeff(m.handle, abi.HighsInt(c), abi.HighsInt(v), value); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeCoeff(%d, %d) failed", ErrNativeCall, c, v)
	}
	return nil
}

// SetObjectiveSense sets whether the model minimizes or maximizes its objective.
func (m *Model) SetObjectiveSense(sense Sense) error {
	abiSense, ok := sense.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid Sense %v", ErrInvalidInput, sense)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ChangeObjectiveSense(m.handle, abiSense); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeObjectiveSense failed", ErrNativeCall)
	}
	return nil
}

// SetObjectiveOffset sets the constant offset added to the objective function.
func (m *Model) SetObjectiveOffset(offset float64) error {
	if err := validateFinite(offset, "offset"); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ChangeObjectiveOffset(m.handle, offset); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeObjectiveOffset failed", ErrNativeCall)
	}
	return nil
}

// PassHessian attaches a sparse quadratic objective Hessian Q (for 0.5 * x^T Q x)
// to the current model.
func (m *Model) PassHessian(spec HessianSpec) error {
	abiFmt, ok := spec.Format.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid HessianFormat %v", ErrInvalidInput, spec.Format)
	}
	if spec.Dim < 0 || spec.Dim > math.MaxInt32 {
		return fmt.Errorf("%w: invalid Hessian dim %d", ErrInvalidInput, spec.Dim)
	}
	if len(spec.Indices) != len(spec.Values) {
		return fmt.Errorf("%w: Hessian Indices length (%d) != Values length (%d)", ErrInvalidInput, len(spec.Indices), len(spec.Values))
	}
	if len(spec.Values) > math.MaxInt32 {
		return fmt.Errorf("%w: too many Hessian nonzeros (%d)", ErrInvalidInput, len(spec.Values))
	}
	if len(spec.Values) > 0 && len(spec.Starts) != spec.Dim {
		return fmt.Errorf("%w: Hessian Starts length (%d) must equal Dim (%d)", ErrInvalidInput, len(spec.Starts), spec.Dim)
	}
	if err := validateSparseMatrix(spec.Starts, spec.Indices, spec.Values, spec.Dim, "Hessian"); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	starts := make([]abi.HighsInt, len(spec.Starts))
	copy(starts, spec.Starts)
	indices := make([]abi.HighsInt, len(spec.Indices))
	copy(indices, spec.Indices)
	values := make([]float64, len(spec.Values))
	copy(values, spec.Values)

	rc := m.api.PassHessian(
		m.handle,
		abi.HighsInt(spec.Dim),
		abi.HighsInt(len(values)),
		abiFmt,
		int32SlicePtr(starts),
		int32SlicePtr(indices),
		float64SlicePtr(values),
	)
	runtime.KeepAlive(starts)
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passHessian failed", ErrNativeCall)
	}
	m.clearHessianOracleLocked()
	return nil
}

// PassModel replaces the model contents in a single batch call (LP, MILP, or QP).
func (m *Model) PassModel(spec ModelSpec) error {
	abiSense, ok := spec.Sense.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid Sense %v", ErrInvalidInput, spec.Sense)
	}
	if err := validateFinite(spec.Offset, "Offset"); err != nil {
		return err
	}

	numCol := len(spec.ColCosts)
	numRow := len(spec.RowLowers)
	if len(spec.ColLowers) != numCol || len(spec.ColUppers) != numCol {
		return fmt.Errorf("%w: ColCosts (%d), ColLowers (%d), and ColUppers (%d) must have equal length",
			ErrInvalidInput, numCol, len(spec.ColLowers), len(spec.ColUppers))
	}
	if len(spec.RowUppers) != numRow {
		return fmt.Errorf("%w: RowLowers (%d) and RowUppers (%d) must have equal length",
			ErrInvalidInput, numRow, len(spec.RowUppers))
	}
	if numCol > math.MaxInt32 || numRow > math.MaxInt32 {
		return fmt.Errorf("%w: model dimensions exceed int32 limits", ErrInvalidInput)
	}
	for i, c := range spec.ColCosts {
		if err := validateFinite(c, fmt.Sprintf("ColCosts[%d]", i)); err != nil {
			return err
		}
	}

	aFmt := abi.MatrixFormatColwise
	if spec.A.Format != MatrixFormatUnknown {
		var ok bool
		aFmt, ok = spec.A.Format.toABI()
		if !ok {
			return fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, spec.A.Format)
		}
	}
	if len(spec.A.Indices) != len(spec.A.Values) {
		return fmt.Errorf("%w: A.Indices (%d) != A.Values (%d)", ErrInvalidInput, len(spec.A.Indices), len(spec.A.Values))
	}
	if len(spec.A.Values) > math.MaxInt32 {
		return fmt.Errorf("%w: too many constraint nonzeros (%d)", ErrInvalidInput, len(spec.A.Values))
	}
	if len(spec.A.Values) > 0 {
		expectedStarts := numCol
		maxIdx := numRow
		if aFmt == abi.MatrixFormatRowwise {
			expectedStarts = numRow
			maxIdx = numCol
		}
		if len(spec.A.Starts) != expectedStarts {
			return fmt.Errorf("%w: A.Starts length (%d) must equal %d", ErrInvalidInput, len(spec.A.Starts), expectedStarts)
		}
		if err := validateSparseMatrix(spec.A.Starts, spec.A.Indices, spec.A.Values, maxIdx, "A"); err != nil {
			return err
		}
	}

	var integrality []abi.HighsInt
	if len(spec.Integrality) > 0 {
		if len(spec.Integrality) != numCol {
			return fmt.Errorf("%w: Integrality length (%d) must equal numCol (%d)", ErrInvalidInput, len(spec.Integrality), numCol)
		}
		integrality = make([]abi.HighsInt, numCol)
		for i, vt := range spec.Integrality {
			at, ok := vt.toABI()
			if !ok {
				return fmt.Errorf("%w: Integrality[%d] invalid VarType %v", ErrInvalidInput, i, vt)
			}
			integrality[i] = at
		}
	}

	qFmt := abi.HessianFormatTriangular
	var qStarts, qIndices []abi.HighsInt
	var qValues []float64
	if spec.Hessian != nil && len(spec.Hessian.Values) > 0 {
		var ok bool
		qFmt, ok = spec.Hessian.Format.toABI()
		if !ok {
			return fmt.Errorf("%w: invalid HessianFormat %v", ErrInvalidInput, spec.Hessian.Format)
		}
		if spec.Hessian.Dim != numCol {
			return fmt.Errorf("%w: Hessian.Dim (%d) must equal numCol (%d)", ErrInvalidInput, spec.Hessian.Dim, numCol)
		}
		if len(spec.Hessian.Indices) != len(spec.Hessian.Values) {
			return fmt.Errorf("%w: Hessian.Indices (%d) != Hessian.Values (%d)", ErrInvalidInput, len(spec.Hessian.Indices), len(spec.Hessian.Values))
		}
		if len(spec.Hessian.Starts) != numCol {
			return fmt.Errorf("%w: Hessian.Starts (%d) must equal numCol (%d)", ErrInvalidInput, len(spec.Hessian.Starts), numCol)
		}
		if err := validateSparseMatrix(spec.Hessian.Starts, spec.Hessian.Indices, spec.Hessian.Values, numCol, "Hessian"); err != nil {
			return err
		}
		qStarts = append([]abi.HighsInt(nil), spec.Hessian.Starts...)
		qIndices = append([]abi.HighsInt(nil), spec.Hessian.Indices...)
		qValues = append([]float64(nil), spec.Hessian.Values...)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	colCost := append([]float64(nil), spec.ColCosts...)
	colLower := make([]float64, numCol)
	colUpper := make([]float64, numCol)
	for i := 0; i < numCol; i++ {
		lo, hi, err := normalizeBounds(spec.ColLowers[i], spec.ColUppers[i], m.inf)
		if err != nil {
			return fmt.Errorf("col %d: %w", i, err)
		}
		colLower[i] = lo
		colUpper[i] = hi
	}
	rowLower := make([]float64, numRow)
	rowUpper := make([]float64, numRow)
	for i := 0; i < numRow; i++ {
		lo, hi, err := normalizeBounds(spec.RowLowers[i], spec.RowUppers[i], m.inf)
		if err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		rowLower[i] = lo
		rowUpper[i] = hi
	}

	var aStarts, aIndices []abi.HighsInt
	var aValues []float64
	if len(spec.A.Values) > 0 {
		aStarts = append([]abi.HighsInt(nil), spec.A.Starts...)
		aIndices = append([]abi.HighsInt(nil), spec.A.Indices...)
		aValues = append([]float64(nil), spec.A.Values...)
	} else {
		// Provide zeroed starts array if columns/rows exist and matrix has 0 nonzeros.
		if aFmt == abi.MatrixFormatRowwise {
			aStarts = make([]abi.HighsInt, numRow)
		} else {
			aStarts = make([]abi.HighsInt, numCol)
		}
	}

	rc := m.api.PassModel(
		m.handle,
		abi.HighsInt(numCol),
		abi.HighsInt(numRow),
		abi.HighsInt(len(aValues)),
		abi.HighsInt(len(qValues)),
		aFmt,
		qFmt,
		abiSense,
		spec.Offset,
		float64SlicePtr(colCost),
		float64SlicePtr(colLower),
		float64SlicePtr(colUpper),
		float64SlicePtr(rowLower),
		float64SlicePtr(rowUpper),
		int32SlicePtr(aStarts),
		int32SlicePtr(aIndices),
		float64SlicePtr(aValues),
		int32SlicePtr(qStarts),
		int32SlicePtr(qIndices),
		float64SlicePtr(qValues),
		int32SlicePtr(integrality),
	)
	runtime.KeepAlive(colCost)
	runtime.KeepAlive(colLower)
	runtime.KeepAlive(colUpper)
	runtime.KeepAlive(rowLower)
	runtime.KeepAlive(rowUpper)
	runtime.KeepAlive(aStarts)
	runtime.KeepAlive(aIndices)
	runtime.KeepAlive(aValues)
	runtime.KeepAlive(qStarts)
	runtime.KeepAlive(qIndices)
	runtime.KeepAlive(qValues)
	runtime.KeepAlive(integrality)

	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passModel failed", ErrNativeCall)
	}
	m.clearHessianOracleLocked()
	m.savedMIPSolutions = nil
	return nil
}

func (m *Model) validateVarLocked(v Var) error {
	numCol := m.api.GetNumCol(m.handle)
	if v < 0 || abi.HighsInt(v) >= numCol {
		return fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, v, numCol)
	}
	return nil
}

func (m *Model) validateUniqueVarSetLocked(vars []Var) ([]abi.HighsInt, error) {
	numCol := m.api.GetNumCol(m.handle)
	seen := make(map[Var]struct{}, len(vars))
	set := make([]abi.HighsInt, len(vars))
	for i, v := range vars {
		if v < 0 || abi.HighsInt(v) >= numCol {
			return nil, fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, v, numCol)
		}
		if _, dup := seen[v]; dup {
			return nil, fmt.Errorf("%w: duplicate variable %d", ErrInvalidInput, v)
		}
		seen[v] = struct{}{}
		set[i] = abi.HighsInt(v)
	}
	return set, nil
}

func (m *Model) validateConstraintLocked(c Constraint) error {
	numRow := m.api.GetNumRow(m.handle)
	if c < 0 || abi.HighsInt(c) >= numRow {
		return fmt.Errorf("%w: constraint index %d out of range [0, %d)", ErrInvalidInput, c, numRow)
	}
	return nil
}

func validateFinite(v float64, name string) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%w: %s must be finite, got %v", ErrInvalidInput, name, v)
	}
	return nil
}

func normalizeBounds(lower, upper, inf float64) (float64, float64, error) {
	if math.IsNaN(lower) || math.IsNaN(upper) {
		return 0, 0, fmt.Errorf("%w: bounds must not be NaN (lower=%v, upper=%v)", ErrInvalidInput, lower, upper)
	}
	if math.IsInf(lower, +1) {
		return 0, 0, fmt.Errorf("%w: lower bound cannot be +Inf", ErrInvalidInput)
	}
	if math.IsInf(upper, -1) {
		return 0, 0, fmt.Errorf("%w: upper bound cannot be -Inf", ErrInvalidInput)
	}
	if math.IsInf(lower, -1) {
		lower = -inf
	}
	if math.IsInf(upper, +1) {
		upper = inf
	}
	return lower, upper, nil
}

func mergeTerms(terms []Term, numCol abi.HighsInt) ([]abi.HighsInt, []float64, error) {
	if len(terms) == 0 {
		return nil, nil, nil
	}
	acc := make(map[abi.HighsInt]float64, len(terms))
	keys := make([]abi.HighsInt, 0, len(terms))
	for _, t := range terms {
		if t.Var < 0 || abi.HighsInt(t.Var) >= numCol {
			return nil, nil, fmt.Errorf("%w: term variable %d out of range [0, %d)", ErrInvalidInput, t.Var, numCol)
		}
		col := abi.HighsInt(t.Var)
		if _, exists := acc[col]; !exists {
			keys = append(keys, col)
		}
		acc[col] += t.Coeff
	}
	slices.Sort(keys)

	indices := make([]abi.HighsInt, 0, len(keys))
	values := make([]float64, 0, len(keys))
	for _, col := range keys {
		v := acc[col]
		if v == 0 {
			continue
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, nil, fmt.Errorf("%w: merged coefficient for variable %d is not finite (%v)", ErrInvalidInput, col, v)
		}
		indices = append(indices, col)
		values = append(values, v)
	}
	return indices, values, nil
}

func validateSparseMatrix(starts, indices []int32, values []float64, maxIndex int, label string) error {
	nnz := int32(len(values))
	var prev int32
	for i, s := range starts {
		if s < 0 || s > nnz {
			return fmt.Errorf("%w: %s.Starts[%d]=%d out of range [0, %d]", ErrInvalidInput, label, i, s, nnz)
		}
		if i > 0 && s < prev {
			return fmt.Errorf("%w: %s.Starts must be non-decreasing", ErrInvalidInput, label)
		}
		prev = s
	}
	for i, idx := range indices {
		if idx < 0 || int(idx) >= maxIndex {
			return fmt.Errorf("%w: %s.Indices[%d]=%d out of range [0, %d)", ErrInvalidInput, label, i, idx, maxIndex)
		}
	}
	for i, v := range values {
		if err := validateFinite(v, fmt.Sprintf("%s.Values[%d]", label, i)); err != nil {
			return err
		}
	}
	return nil
}

func float64SlicePtr(s []float64) *float64 {
	if len(s) == 0 {
		return nil
	}
	return &s[0]
}

func int32SlicePtr(s []abi.HighsInt) *abi.HighsInt {
	if len(s) == 0 {
		return nil
	}
	return &s[0]
}
