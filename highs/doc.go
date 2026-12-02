// Package highs provides a pure-Go (CGO_ENABLED=0) binding for the HiGHS
// linear, mixed-integer linear, and quadratic optimization solver (libhighs).
//
// Shared libraries are loaded dynamically through purego after strict path
// validation, SHA-256 verification, symbol resolution, and ABI version checks.
//
// Basic usage:
//
//	lib, err := highs.AutoLoad(ctx, "")
//	if err != nil {
//	    return err
//	}
//	m, err := lib.NewModel()
//	if err != nil {
//	    return err
//	}
//	defer m.Close()
//
//	x, _ := m.AddContinuousVar(0, math.Inf(1), 1)
//	y, _ := m.AddContinuousVar(0, math.Inf(1), 2)
//	_, _ = m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
//	sol, err := m.Solve(ctx)
package highs
