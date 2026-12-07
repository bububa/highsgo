package highs

import (
	"fmt"
	"runtime"

	"github.com/bububa/highsgo/internal/abi"
)

func validateNonEmptyCString(s, label string) ([]byte, error) {
	if s == "" {
		return nil, fmt.Errorf("%w: empty %s", ErrInvalidInput, label)
	}
	cstr, err := abi.CString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrInvalidInput, label, err)
	}
	return cstr, nil
}

// ReadModel reads an optimization model (e.g. .lp or .mps) from path into the model.
func (m *Model) ReadModel(path string) error {
	cpath, err := validateNonEmptyCString(path, "model path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.ReadModel(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_readModel(%q) failed", ErrNativeCall, path)
	}
	m.clearHessianOracleLocked()
	m.savedMIPSolutions = nil
	return nil
}

// WriteModel writes the current model (e.g. .lp or .mps) to path.
func (m *Model) WriteModel(path string) error {
	cpath, err := validateNonEmptyCString(path, "model path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WriteModel(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writeModel(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// WritePresolvedModel writes the presolved model to path.
func (m *Model) WritePresolvedModel(path string) error {
	cpath, err := validateNonEmptyCString(path, "presolved model path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WritePresolvedModel(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writePresolvedModel(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// WriteSolution writes the current solution in HiGHS raw format to path.
func (m *Model) WriteSolution(path string) error {
	cpath, err := validateNonEmptyCString(path, "solution path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WriteSolution(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writeSolution(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// WriteSolutionPretty writes the current solution in a human-readable format to path.
func (m *Model) WriteSolutionPretty(path string) error {
	cpath, err := validateNonEmptyCString(path, "solution path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WriteSolutionPretty(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writeSolutionPretty(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// ReadOptions reads solver options from path.
func (m *Model) ReadOptions(path string) error {
	cpath, err := validateNonEmptyCString(path, "options path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.ReadOptions(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_readOptions(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// WriteOptions writes all current solver options to path.
func (m *Model) WriteOptions(path string) error {
	cpath, err := validateNonEmptyCString(path, "options path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WriteOptions(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writeOptions(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// WriteOptionsDeviations writes only non-default solver options to path.
func (m *Model) WriteOptionsDeviations(path string) error {
	cpath, err := validateNonEmptyCString(path, "options path")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.WriteOptionsDeviations(m.handle, &cpath[0])
	runtime.KeepAlive(cpath)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_writeOptionsDeviations(%q) failed", ErrNativeCall, path)
	}
	return nil
}

// SetModelName assigns a name to the model (used when exporting .lp/.mps files).
func (m *Model) SetModelName(name string) error {
	cname, err := validateNonEmptyCString(name, "model name")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.PassModelName(m.handle, &cname[0])
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passModelName(%q) failed", ErrNativeCall, name)
	}
	return nil
}

// SetVarName assigns a human-readable name to variable v.
func (m *Model) SetVarName(v Var, name string) error {
	cname, err := validateNonEmptyCString(name, "variable name")
	if err != nil {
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

	rc := m.api.PassColName(m.handle, abi.HighsInt(v), &cname[0])
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passColName(%d, %q) failed", ErrNativeCall, v, name)
	}
	return nil
}

// SetConstraintName assigns a human-readable name to constraint c.
func (m *Model) SetConstraintName(c Constraint, name string) error {
	cname, err := validateNonEmptyCString(name, "constraint name")
	if err != nil {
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

	rc := m.api.PassRowName(m.handle, abi.HighsInt(c), &cname[0])
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passRowName(%d, %q) failed", ErrNativeCall, c, name)
	}
	return nil
}

// VarName returns the name assigned to variable v.
func (m *Model) VarName(v Var) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}
	if err := m.validateVarLocked(v); err != nil {
		return "", err
	}

	buf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetColName(m.handle, abi.HighsInt(v), &buf[0])
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return "", fmt.Errorf("%w: Highs_getColName(%d) failed", ErrNativeCall, v)
	}
	return abi.GoStringFromBuffer(buf), nil
}

// ConstraintName returns the name assigned to constraint c.
func (m *Model) ConstraintName(c Constraint) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}
	if err := m.validateConstraintLocked(c); err != nil {
		return "", err
	}

	buf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetRowName(m.handle, abi.HighsInt(c), &buf[0])
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return "", fmt.Errorf("%w: Highs_getRowName(%d) failed", ErrNativeCall, c)
	}
	return abi.GoStringFromBuffer(buf), nil
}

// VarByName looks up the variable index for name.
// Returns an error wrapping ErrNativeCall if no unique variable matches name.
func (m *Model) VarByName(name string) (Var, error) {
	cname, err := validateNonEmptyCString(name, "variable name")
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var col abi.HighsInt
	rc := m.api.GetColByName(m.handle, &cname[0], &col)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getColByName(%q) failed", ErrNativeCall, name)
	}
	return Var(col), nil
}

// ConstraintByName looks up the constraint index for name.
// Returns an error wrapping ErrNativeCall if no unique constraint matches name.
func (m *Model) ConstraintByName(name string) (Constraint, error) {
	cname, err := validateNonEmptyCString(name, "constraint name")
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var row abi.HighsInt
	rc := m.api.GetRowByName(m.handle, &cname[0], &row)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: Highs_getRowByName(%q) failed", ErrNativeCall, name)
	}
	return Constraint(row), nil
}
