package highs

import (
	"fmt"
	"math"
	"runtime"

	"github.com/bububa/highsgo/internal/abi"
)

func validateLinearObjective(obj LinearObjective, numCol int, label string) error {
	if err := validateFinite(obj.Weight, label+".Weight"); err != nil {
		return err
	}
	if obj.Weight == 0 {
		return fmt.Errorf("%w: %s.Weight must be non-zero", ErrInvalidInput, label)
	}
	if err := validateFinite(obj.Offset, label+".Offset"); err != nil {
		return err
	}
	if err := validateFinite(obj.AbsTolerance, label+".AbsTolerance"); err != nil {
		return err
	}
	if err := validateFinite(obj.RelTolerance, label+".RelTolerance"); err != nil {
		return err
	}
	if obj.Priority < math.MinInt32 || obj.Priority > math.MaxInt32 {
		return fmt.Errorf("%w: %s.Priority %d overflows int32", ErrInvalidInput, label, obj.Priority)
	}
	if len(obj.Coeffs) != numCol {
		return fmt.Errorf("%w: %s.Coeffs length (%d) must equal numCol (%d)", ErrInvalidInput, label, len(obj.Coeffs), numCol)
	}
	for i, c := range obj.Coeffs {
		if err := validateFinite(c, fmt.Sprintf("%s.Coeffs[%d]", label, i)); err != nil {
			return err
		}
	}
	return nil
}

// AddLinearObjective appends one linear objective for multi-objective
// lexicographic optimization.
func (m *Model) AddLinearObjective(obj LinearObjective) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	if err := validateLinearObjective(obj, numCol, "objective"); err != nil {
		return err
	}

	coeffs := append([]float64(nil), obj.Coeffs...)
	rc := m.api.AddLinearObjective(
		m.handle,
		obj.Weight,
		obj.Offset,
		float64SlicePtr(coeffs),
		obj.AbsTolerance,
		obj.RelTolerance,
		abi.HighsInt(obj.Priority),
	)
	runtime.KeepAlive(coeffs)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_addLinearObjective failed", ErrNativeCall)
	}
	return nil
}

// SetLinearObjectives replaces all multi-objective definitions on the model.
// Passing zero objectives clears all linear objectives.
func (m *Model) SetLinearObjectives(objs ...LinearObjective) error {
	if len(objs) > math.MaxInt32 {
		return fmt.Errorf("%w: too many linear objectives (%d)", ErrInvalidInput, len(objs))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(objs) == 0 {
		if rc := m.api.ClearLinearObjectives(m.handle); rc == abi.StatusError {
			return fmt.Errorf("%w: Highs_clearLinearObjectives failed", ErrNativeCall)
		}
		return nil
	}

	numCol := int(m.api.GetNumCol(m.handle))
	n := len(objs)
	weights := make([]float64, n)
	offsets := make([]float64, n)
	coeffs := make([]float64, n*numCol)
	absTols := make([]float64, n)
	relTols := make([]float64, n)
	priorities := make([]abi.HighsInt, n)

	for i, obj := range objs {
		if err := validateLinearObjective(obj, numCol, fmt.Sprintf("objs[%d]", i)); err != nil {
			return err
		}
		weights[i] = obj.Weight
		offsets[i] = obj.Offset
		copy(coeffs[i*numCol:(i+1)*numCol], obj.Coeffs)
		absTols[i] = obj.AbsTolerance
		relTols[i] = obj.RelTolerance
		priorities[i] = abi.HighsInt(obj.Priority)
	}

	rc := m.api.PassLinearObjectives(
		m.handle,
		abi.HighsInt(n),
		&weights[0],
		&offsets[0],
		float64SlicePtr(coeffs),
		&absTols[0],
		&relTols[0],
		&priorities[0],
	)
	runtime.KeepAlive(weights)
	runtime.KeepAlive(offsets)
	runtime.KeepAlive(coeffs)
	runtime.KeepAlive(absTols)
	runtime.KeepAlive(relTols)
	runtime.KeepAlive(priorities)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passLinearObjectives failed", ErrNativeCall)
	}
	return nil
}

// ClearLinearObjectives removes all multi-objective definitions from the model.
func (m *Model) ClearLinearObjectives() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ClearLinearObjectives(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_clearLinearObjectives failed", ErrNativeCall)
	}
	return nil
}
