# Usage Guide

This guide covers practical usage patterns for `github.com/bububa/highsgo/highs`.

---

## 1. Loading `libhighs`

### Automatic discovery + verified download (`AutoLoad`)

`AutoLoad` searches explicit paths, the versioned cache directory (`<downloadPath>/highs-1.16.1`), and OS standard library paths. If no verified library is found, it downloads the pinned `Highs.Native` archive, extracts the platform library to a `0700` cache directory, verifies its SHA-256 before atomic install, and loads it.

```go
ctx := context.Background()

// Uses os.UserCacheDir()/highsgo as the cache directory.
lib, err := highs.AutoLoad(ctx, "")
if err != nil {
	return err
}
```

### Air-gapped / explicit file (fail-closed)

To load one exact pre-installed library without touching system directories or the network:

```go
lib, err := highs.AutoLoad(ctx, "",
	highs.WithSearchPaths("/opt/vendor/highs/libhighs.dylib"),
	highs.WithSkipSystemPaths(true),
	highs.WithDisableDownload(true),
)
```

Or call `highs.Load` directly with an explicit SHA-256 digest:

```go
lib, err := highs.Load("/opt/vendor/highs/libhighs.dylib", expectedSHA256)
```

### Custom mirror & HTTP client

```go
lib, err := highs.AutoLoad(ctx, "/var/cache/myapp/highs",
	highs.WithDownloadBaseURL("https://artifacts.internal.example/nuget/highs.native"),
	highs.WithHTTPClient(customHTTPClient),
)
```

### Enabling the HiPO interior-point solver (opt-in `Highs.Native.Extras`)

`Highs.Native.Extras` is licensed under `Apache-2.0 AND BSD-3-Clause` and is disabled by default. Because HiGHS probes optional extras on early solves and caches the result process-wide, always initialize extras immediately after loading `Library` (before the first `Model.Solve` call in the process):

```go
// Option 1: auto-download & verify both libhighs and libhighs_extras together.
lib, err := highs.AutoLoad(ctx, "", highs.WithHiPOExtras(true))
if err != nil {
	return err
}

// Option 2: initialize a pre-installed local extras library explicitly (fail-closed SHA-256).
// err = lib.InitExtras("/opt/vendor/highs/libhighs_extras.dylib", expectedExtrasSHA256)

m, err := lib.NewModel(highs.WithSolver("hipo"))
```

---

## 2. Continuous LP (Minimization & Maximization)

```go
m, err := lib.NewModel()
if err != nil {
	return err
}
defer m.Close()

if err := m.SetObjectiveSense(highs.Maximize); err != nil {
	return err
}

// Maximize 5a + 4b subject to:
//   a + b == 10
//   2a + b <= 16
//   0 <= a <= 10, 0 <= b <= 10
a, err := m.AddContinuousVar(0, 10, 5)
if err != nil {
	return err
}
b, err := m.AddContinuousVar(0, 10, 4)
if err != nil {
	return err
}

cEq, err := m.AddEQ(10, highs.Term{Var: a, Coeff: 1}, highs.Term{Var: b, Coeff: 1})
if err != nil {
	return err
}
_, err = m.AddLE(16, highs.Term{Var: a, Coeff: 2}, highs.Term{Var: b, Coeff: 1})
if err != nil {
	return err
}

sol, err := m.Solve(ctx)
if err != nil {
	return err
}
if sol.IsOptimal() {
	fmt.Printf("obj=%.2f a=%.2f b=%.2f eqDual=%.2f\n",
		sol.Objective, sol.Value(a), sol.Value(b), sol.RowDual(cEq))
}
```

Duplicate variables passed in a single `AddConstraint` / `AddLE` / `AddGE` / `AddEQ` call are merged deterministically by summing their coefficients before calling HiGHS.

---

## 3. Mixed-Integer Linear Programming (MILP)

```go
m, err := lib.NewModel(
	highs.WithTimeLimit(5*time.Second),
	highs.WithMIPRelGap(1e-4),
	highs.WithRandomSeed(42),
	highs.WithSaveMIPSolutions(true), // or highs.WithMIPSolutionPool(highs.MIPSolutionPoolAllFeasible, 10)
)
if err != nil {
	return err
}
defer m.Close()

_ = m.SetObjectiveSense(highs.Maximize)

// Binary activation y[i] and integer units q[i] linked by y[i] <= q[i] <= 8*y[i].
y0, _ := m.AddBinaryVar(-2) // fixed activation cost 2
q0, _ := m.AddIntVar(0, 8, 9)
_, _ = m.AddGE(0, highs.Term{Var: q0, Coeff: 1}, highs.Term{Var: y0, Coeff: -1})
_, _ = m.AddLE(0, highs.Term{Var: q0, Coeff: 1}, highs.Term{Var: y0, Coeff: -8})

y1, _ := m.AddBinaryVar(-3)
q1, _ := m.AddIntVar(0, 8, 10)
_, _ = m.AddGE(0, highs.Term{Var: q1, Coeff: 1}, highs.Term{Var: y1, Coeff: -1})
_, _ = m.AddLE(0, highs.Term{Var: q1, Coeff: 1}, highs.Term{Var: y1, Coeff: -8})

// Budget: 5*q0 + 7*q1 <= 40
_, _ = m.AddLE(40, highs.Term{Var: q0, Coeff: 5}, highs.Term{Var: q1, Coeff: 7})

sol, err := m.Solve(ctx)
if err != nil {
	return err
}
fmt.Printf("status=%s obj=%.2f q0=%.0f q1=%.0f nodes=%d gap=%.4f\n",
	sol.Status, sol.Objective, sol.Value(q0), sol.Value(q1),
	sol.Info.MIPNodeCount, sol.Info.MIPGap)

// Retrieve Go-owned MIP incumbent history (parity with HiGHS C++ getSavedMipSolutions):
saved, _ := m.SavedMIPSolutions()
for i, s := range saved {
	fmt.Printf("  incumbent[%d]: obj=%.2f q0=%.0f q1=%.0f\n", i, s.Objective, s.Value(q0), s.Value(q1))
}
```

---

## 4. Convex Quadratic Programming (QP)

HiGHS solves convex QPs minimizing `0.5 * x^T Q x + c^T x + offset`. Provide the lower-triangular part of `Q` in CSC format via `PassHessian` (or batch `PassModel`):

```go
m, err := lib.NewModel()
if err != nil {
	return err
}
defer m.Close()

// Minimize x^2 + y^2 - 4x - 6y  (Q = diag(2, 2)) subject to x + y <= 4, x, y >= 0
x, _ := m.AddContinuousVar(0, math.Inf(1), -4)
y, _ := m.AddContinuousVar(0, math.Inf(1), -6)
_, _ = m.AddLE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})

err = m.PassHessian(highs.HessianSpec{
	Dim:     2,
	Format:  highs.HessianFormatTriangular,
	Starts:  []int32{0, 1},
	Indices: []int32{0, 1},
	Values:  []float64{2, 2},
})
if err != nil {
	return err
}

sol, err := m.Solve(ctx)
if err != nil {
	return err
}
fmt.Printf("obj=%.4f x=%.4f y=%.4f\n", sol.Objective, sol.Value(x), sol.Value(y))
```

---

## 5. Context Deadlines, Cooperative Cancellation & Concurrency

### Deadlines and cancellation

```go
ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
defer cancel()

sol, err := m.Solve(ctx)
if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
	// sol may still hold the best incumbent MIP solution found before interruption.
	if sol != nil && sol.HasPrimalSolution() {
		fmt.Printf("interrupted (%s) with incumbent obj=%.4f\n", sol.Status, sol.Objective)
	}
}
```

### Concurrent solves across goroutines

`NewModel()` defaults to `threads = 1` and `output_flag = false` specifically so Go services can run many independent `*Model` instances concurrently across goroutines without thread oversubscription:

```go
var wg sync.WaitGroup
for _, job := range jobs {
	wg.Add(1)
	go func(j Job) {
		defer wg.Done()
		m, err := lib.NewModel()
		if err != nil {
			return
		}
		defer m.Close()
		// build & solve j independently
	}(job)
}
wg.Wait()
```

---

## 6. Warm Start & LP Basis Reuse

### LP basis warm start (rolling re-optimization)

```go
sol, err := m.Solve(ctx)
if err != nil {
	return err
}
if sol.Info.BasisValid {
	basis, err := m.Basis()
	if err != nil {
		return err
	}
	// Adjust bounds/RHS and re-solve starting from the previous simplex basis.
	_ = m.SetConstraintBounds(c1, 5, math.Inf(1))
	_ = m.SetBasis(basis)
	sol2, err := m.Solve(ctx)
	_ = sol2

	// Persist or reload official HiGHS v2 .bas files (interoperable with HiGHS CLI/C++/highspy):
	_ = m.WriteBasis("warmstart.bas")
	_ = m.ReadBasis("warmstart.bas") // also supports WriteBasisTo(io.Writer) / ReadBasisFrom(io.Reader)
}
```

### MILP warm start (partial or full primal solution)

```go
// Partial warm start (HiGHS completes unspecified variables).
err := m.SetSparseSolution(
	highs.VarValue{Var: x, Value: 1},
	highs.VarValue{Var: y, Value: 1},
)

// Or full warm start using a previous solution.
err = m.SetSolution(highs.SolutionInput{
	ColValues: prevSol.ColValues,
})
```

---

## 7. Model / Solution File I/O & Naming

```go
_ = m.SetModelName("diet")
_ = m.SetVarName(x, "oats")
_ = m.SetConstraintName(c1, "protein")

// Export human-readable LP file for debugging or reload later.
_ = m.WriteModel("diet.lp")
_ = m.WriteSolutionPretty("diet.sol")
_ = m.WriteOptionsDeviations("opts.txt")

// Load into another Model and look up variables by name.
m2, _ := lib.NewModel()
defer m2.Close()
_ = m2.ReadModel("diet.lp")
oats, _ := m2.VarByName("oats")
```

---

## 8. Batch Operations & Memory Reclamation

```go
// Add constraints in a single native call (duplicate terms per row are merged).
cs, err := m.AddConstraints(
	highs.ConstraintSpec{
		Lower: math.Inf(-1),
		Upper: 10,
		Terms: []highs.Term{{Var: x, Coeff: 1}, {Var: y, Coeff: 2}},
	},
)

// Bulk modify or convert MILP -> LP relaxation.
_ = m.SetVarsCost([]highs.Var{x, y}, []float64{3, 5})
_ = m.ClearIntegrality()
_ = m.DeleteConstraints(cs[0])

// Long-running services reusing a Model can shrink retained C++ heap buffers:
_ = m.ReleaseMemory()
```

---

## 9. Infeasibility Diagnostics (IIS), Relaxation & Rays

```go
// Pinpoint minimal conflicting constraints/bounds when a model is infeasible.
_ = m.SetIISStrategy(highs.IISStrategyFromLPRowPriority)
iis, err := m.IIS()
if err == nil && !iis.IsEmpty() {
	fmt.Printf("conflicting vars=%v constraints=%v\n", iis.Vars, iis.Constraints)
}

// Compute minimum-penalty RHS relaxation (negative penalty forbids relaxing bounds).
relSol, err := m.FeasibilityRelaxation(ctx, highs.FeasibilityRelaxationSpec{
	GlobalLowerPenalty: -1,
	GlobalUpperPenalty: -1,
	GlobalRHSPenalty:   1,
})
if err == nil && relSol.HasPrimalSolution() {
	fmt.Printf("relaxed x=%.4f\n", relSol.Value(x))
}

// Certificates for Benders cuts / unboundedness proofs:
dualRay, hasDual, _ := m.DualRay()
primalRay, hasPrimal, _ := m.PrimalRay()
_, _, _, _ = dualRay, hasDual, primalRay, hasPrimal
```

---

## 10. Multi-Objective Lexicographic Optimization

```go
// Higher Priority is optimized first; Weight > 0 minimizes, Weight < 0 maximizes.
err := m.SetLinearObjectives(
	highs.LinearObjective{
		Weight:       -1, // maximize primary objective
		Coeffs:       []float64{1, 1},
		AbsTolerance: 0,
		RelTolerance: 0.01, // allow up to 1% degradation for lower-priority objective
		Priority:     2,
	},
	highs.LinearObjective{
		Weight:   1, // minimize secondary objective
		Coeffs:   []float64{1, 0},
		Priority: 1,
	},
)
```

---

## 11. User Callbacks (Logging, MIP Progress & Solution Injection)

`SetCallback` never mutates solver options implicitly. To receive `CallbackLogging` without printing to stdout, explicitly enable `output_flag` and disable `log_to_console`:

```go
_ = m.SetOutputFlag(true)
_ = m.SetOptionBool("log_to_console", false)

err := m.SetCallback(func(ev highs.CallbackEvent, action *highs.CallbackAction) {
	switch ev.Type {
	case highs.CallbackLogging:
		log.Print(ev.Message)
	case highs.CallbackMipImprovingSolution:
		fmt.Printf("MIP gap=%.4f primal=%.4f dual=%.4f\n",
			ev.MIPGap, ev.MIPPrimalBound, ev.MIPDualBound)
		if ev.MIPGap < 0.02 {
			action.Interrupt()
		}
	case highs.CallbackMipGetCutPool:
		if ev.CutPool != nil {
			fmt.Printf("root cut pool: %d cuts (%d nnz)\n", ev.CutPool.NumCuts, len(ev.CutPool.Values))
		}
	}
}, highs.CallbackLogging, highs.CallbackMipImprovingSolution, highs.CallbackMipGetCutPool)
```

---

## 12. Linear & Quadratic Expression Builders (`LinExpr` & `QuadExpr`)

Build readable linear constraints and quadratic objectives with zero external dependencies. `QuadExpr` uses natural algebraic coefficients (`AddSquare(a, x)` = `a*x^2`, `AddQuad(b, x, y)` = `b*x*y`) and automatically handles diagonal doubling and symmetric cross-term folding into HiGHS's lower-triangular `0.5 * x^T Q x` Hessian:

```go
// Linear constraint: 2*x - y + 5 <= 12  (internally shifted to 2*x - y <= 7)
expr := highs.NewExpr().Add(2, x).Sub(1, y).AddConst(5)
_, err := m.AddExprLE(expr, 12)

// Quadratic objective: Minimize (x - 1.5)^2 + (y - 2.5)^2 + x*y + 3
qObj := highs.NewQuadExpr().
	AddSquaredLinExpr(1, highs.NewExpr().AddVar(x).AddConst(-1.5)).
	AddSquaredLinExpr(1, highs.NewExpr().AddVar(y).AddConst(-2.5)).
	AddQuad(1, x, y).
	AddConst(3)
err = m.SetQuadObjective(qObj, highs.Minimize)
```

---

## 13. Sensitivity Analysis (Ranging) & Simplex Basis Operations

After solving an LP to optimality with a valid simplex basis:

```go
ranging, err := m.Ranging()
if err == nil {
	fmt.Printf("x cost range: [%.4f, %.4f]\n",
		ranging.ColCostDown.Value[x], ranging.ColCostUp.Value[x])
}

basicVars, _ := m.BasicVariables()
solB, _ := m.BasisSolve([]float64{4, 6})
invRow, _ := m.BasisInverseRow(0)
_, _, _ = basicVars, solB, invRow
```

---

## 14. Matrix-Free QP Hessian Oracle (v1.16.0)

Supply matrix-vector products `Q*x` dynamically without materializing a dense/sparse Hessian matrix. Implement `HessianOracle` (and optionally `HessianEntryOracle` / `HessianColumnOracle` for faster element/column queries):

```go
type diagOracle struct{ diag []float64 }

func (o diagOracle) Product(x []float64) ([]float64, error) {
	out := make([]float64, len(o.diag))
	for i, d := range o.diag {
		out[i] = d * x[i]
	}
	return out, nil
}

if err := m.PassHessianOracle(2, diagOracle{diag: []float64{2, 2}}); err != nil {
	return err
}
if err := m.CheckHessianOracle(); err != nil {
	return err
}
sol, err := m.Solve(ctx)
```

---

## 15. Presolve / Postsolve, Model Readback & Option Introspection

```go
// Inspect presolved LP, standard-form LP, partial slices, IIS sub-LP, or full model spec.
_ = m.EnsureColwise()
_ = m.Presolve()
presolved, _ := m.PresolvedLP(highs.MatrixFormatColwise)
sf, _ := m.StandardFormLP() // min Offset + Cost^T x_sf s.t. A*x_sf = RHS, x_sf >= 0
// sf.ToModelSpec() can be passed directly to PassModel; map solutions back with:
// origX, _ := sf.RecoverColValues(solSF.ColValues)
// origObj := sf.OriginalObjective(solSF.Objective)
subsetVars, _ := m.VarsByRange(x, y)
subsetRows, _ := m.ConstraintsBySet(c1)
iisLP, _ := m.IISLP(highs.MatrixFormatColwise)
fullSpec, _ := m.Model(highs.MatrixFormatColwise)
_, _, _, _, _, _ = presolved, sf, subsetVars, subsetRows, iisLP, fullSpec

// Inspect option/info metadata, set options from strings, reset defaults, or query HiGHS git hash.
fmt.Println("libhighs git hash:", lib.GitHash())
_ = m.SetOptionValue("time_limit", "15.5")
info, _ := m.DoubleOptionValues("time_limit")
fmt.Printf("time_limit current=%.2f default=%.2f range=[%.2f, %.2f]\n",
	info.Current, info.Default, info.Min, info.Max)
simplexIters, _ := m.InfoInt("simplex_iteration_count")
fmt.Println("simplex iterations:", simplexIters)
_ = m.ResetOptions()
```

---

## 16. Inspecting Sentinel Errors

All errors wrap exported sentinels with `%w`:

- `highs.ErrUnsupportedPlatform` — target `GOOS/GOARCH` is not accepted
- `highs.ErrUnsafeLibraryPath` — relative/NUL/UNC/non-regular or group/world-writable path
- `highs.ErrChecksumMismatch` — SHA-256 mismatch or invalid hex digest
- `highs.ErrMissingSymbol` — missing C API export in `libhighs`
- `highs.ErrVersionMismatch` — version or `sizeof(HighsInt)` mismatch
- `highs.ErrLibraryOpen` — OS dynamic loader failure
- `highs.ErrLibraryNotFound` — no verified library found and download disabled
- `highs.ErrInvalidInput` — invalid Go argument (`nil` context, `NaN`, out-of-range index, etc.)
- `highs.ErrClosed` — method called on a closed `*Model`
- `highs.ErrNativeCall` — underlying HiGHS C API returned `kHighsStatusError`
