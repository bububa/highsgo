package highs_test

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bububa/highsgo/highs"
	"github.com/bububa/highsgo/internal/abi"
)

var (
	nativeLibOnce     sync.Once
	nativeLib         *highs.Library
	nativeLibErr      error
	nativeExtrasReady bool
	nativeExtrasErr   error
)

func loadNativeLibrary(t *testing.T) *highs.Library {
	t.Helper()
	if !abi.IsPlatformAccepted(runtime.GOOS, runtime.GOARCH) {
		t.Skipf("skipping native test on unaccepted platform %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	nativeLibOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		if explicit := os.Getenv("HIGHS_LIB_PATH"); explicit != "" {
			art, err := abi.CurrentArtifact()
			if err != nil {
				nativeLibErr = err
				return
			}
			nativeLib, nativeLibErr = highs.Load(explicit, art.SHA256)
		} else {
			// Try local cache / system discovery first without network.
			lib, err := highs.AutoLoad(ctx, "", highs.WithDisableDownload(true))
			if err == nil {
				nativeLib = lib
			} else if os.Getenv("HIGHS_ALLOW_DOWNLOAD") == "1" || os.Getenv("CI") == "true" {
				nativeLib, nativeLibErr = highs.AutoLoad(ctx, "")
			} else {
				nativeLibErr = err
			}
		}

		if nativeLibErr != nil || nativeLib == nil {
			return
		}

		// Initialize optional HiPO extras immediately after loading libhighs
		// (before any Model.Solve call in the process triggers HiGHS's
		// process-wide first-call extras cache).
		extrasArt, err := abi.CurrentExtrasArtifact()
		if err != nil {
			return
		}
		if explicitExtras := os.Getenv("HIGHS_EXTRAS_PATH"); explicitExtras != "" {
			if err := nativeLib.InitExtras(explicitExtras, extrasArt.SHA256); err != nil {
				nativeExtrasErr = err
			} else {
				nativeExtrasReady = true
			}
			return
		}
		if err := nativeLib.AutoInitExtras(ctx, "", highs.WithDisableDownload(true)); err == nil {
			nativeExtrasReady = true
		} else if os.Getenv("HIGHS_ALLOW_DOWNLOAD") == "1" || os.Getenv("CI") == "true" {
			if err := nativeLib.AutoInitExtras(ctx, ""); err != nil {
				nativeExtrasErr = err
			} else {
				nativeExtrasReady = true
			}
		}
	})

	if nativeLibErr != nil {
		if os.Getenv("HIGHS_ALLOW_DOWNLOAD") == "1" || os.Getenv("HIGHS_LIB_PATH") != "" || os.Getenv("CI") == "true" {
			t.Fatalf("failed to load native libhighs: %v", nativeLibErr)
		}
		t.Skipf("native libhighs not installed locally (%v); set HIGHS_LIB_PATH or HIGHS_ALLOW_DOWNLOAD=1 to run native tests", nativeLibErr)
	}
	return nativeLib
}

func assertNear(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.10f, want %.10f (tol %.1e)", name, got, want, tol)
	}
}

func TestNativeContinuousLP(t *testing.T) {
	lib := loadNativeLibrary(t)
	if lib.Version() != highs.PinnedVersion() {
		t.Fatalf("Version = %q, want %q", lib.Version(), highs.PinnedVersion())
	}

	// Minimize 2x + 3y subject to:
	//   x + y >= 4
	//   x + 2y >= 6
	//   x, y >= 0
	// Optimum: x = 2, y = 2, obj = 10.
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}

	x, err := m.AddContinuousVar(0, math.Inf(1), 2)
	if err != nil {
		t.Fatalf("AddContinuousVar x: %v", err)
	}
	y, err := m.AddContinuousVar(0, math.Inf(1), 3)
	if err != nil {
		t.Fatalf("AddContinuousVar y: %v", err)
	}
	c1, err := m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
	if err != nil {
		t.Fatalf("AddGE c1: %v", err)
	}
	c2, err := m.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})
	if err != nil {
		t.Fatalf("AddGE c2: %v", err)
	}

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve min LP: %v", err)
	}
	// Close immediately to verify Solution is 100% Go-owned.
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if !sol.IsOptimal() || !sol.HasPrimalSolution() || !sol.HasDualSolution() {
		t.Fatalf("unexpected LP solution status: %+v", sol)
	}
	assertNear(t, "min obj", sol.Objective, 10.0, 1e-6)
	assertNear(t, "x", sol.Value(x), 2.0, 1e-6)
	assertNear(t, "y", sol.Value(y), 2.0, 1e-6)
	assertNear(t, "row c1", sol.RowValue(c1), 4.0, 1e-6)
	assertNear(t, "row c2", sol.RowValue(c2), 6.0, 1e-6)
	assertNear(t, "dual c1", sol.RowDual(c1), 1.0, 1e-6)
	assertNear(t, "dual c2", sol.RowDual(c2), 1.0, 1e-6)

	// Maximization LP with equality + inequality:
	// Maximize 5a + 4b subject to:
	//   a + b == 10
	//   2a + b <= 16
	//   0 <= a <= 10, 0 <= b <= 10
	// Optimum: a = 6, b = 4, obj = 46.
	m2, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel max: %v", err)
	}
	defer m2.Close()

	if err := m2.SetObjectiveSense(highs.Maximize); err != nil {
		t.Fatalf("SetObjectiveSense: %v", err)
	}
	a, _ := m2.AddContinuousVar(0, 10, 5)
	b, _ := m2.AddContinuousVar(0, 10, 4)
	_, _ = m2.AddEQ(10, highs.Term{Var: a, Coeff: 1}, highs.Term{Var: b, Coeff: 1})
	_, _ = m2.AddLE(16, highs.Term{Var: a, Coeff: 2}, highs.Term{Var: b, Coeff: 1})

	sol2, err := m2.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve max LP: %v", err)
	}
	if !sol2.IsOptimal() {
		t.Fatalf("max LP status = %v, want Optimal", sol2.Status)
	}
	assertNear(t, "max obj", sol2.Objective, 46.0, 1e-6)
	assertNear(t, "a", sol2.Value(a), 6.0, 1e-6)
	assertNear(t, "b", sol2.Value(b), 4.0, 1e-6)
}

func TestNativeBinaryIP(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	if err := m.SetObjectiveSense(highs.Maximize); err != nil {
		t.Fatalf("SetObjectiveSense: %v", err)
	}

	// Group A (EXACTLY_ONE): pick exactly one of a0, a1, a2
	a0, _ := m.AddBinaryVar(3)
	a1, _ := m.AddBinaryVar(7)
	a2, _ := m.AddBinaryVar(5)
	_, _ = m.AddEQ(1, highs.Term{Var: a0, Coeff: 1}, highs.Term{Var: a1, Coeff: 1}, highs.Term{Var: a2, Coeff: 1})

	// Group B (AT_MOST_ONE): b0, b1 with b0 incompatible with a1
	b0, _ := m.AddBinaryVar(6)
	b1, _ := m.AddBinaryVar(4)
	_, _ = m.AddLE(1, highs.Term{Var: b0, Coeff: 1}, highs.Term{Var: b1, Coeff: 1})
	_, _ = m.AddLE(1, highs.Term{Var: a1, Coeff: 1}, highs.Term{Var: b0, Coeff: 1})

	// Monotonic chain: c0 >= c1 >= c2, where c0=-2, c1=1, c2=5 (best is taking all 3: net +4)
	c0, _ := m.AddBinaryVar(-2)
	c1, _ := m.AddBinaryVar(1)
	c2, _ := m.AddBinaryVar(5)
	_, _ = m.AddGE(0, highs.Term{Var: c0, Coeff: 1}, highs.Term{Var: c1, Coeff: -1})
	_, _ = m.AddGE(0, highs.Term{Var: c1, Coeff: 1}, highs.Term{Var: c2, Coeff: -1})

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve Binary IP: %v", err)
	}
	if !sol.IsOptimal() {
		t.Fatalf("status = %v, want Optimal", sol.Status)
	}
	// Best choice:
	//   Group A+B: (a1=1, b1=1 -> 7+4=11) vs (a2=1, b0=1 -> 5+6=11). Both give 11!
	//   Chain C: c0=c1=c2=1 -> +4. Total = 15.
	assertNear(t, "binary IP obj", sol.Objective, 15.0, 1e-6)
	assertNear(t, "c0", sol.Value(c0), 1.0, 1e-6)
	assertNear(t, "c1", sol.Value(c1), 1.0, 1e-6)
	assertNear(t, "c2", sol.Value(c2), 1.0, 1e-6)
	assertNear(t, "exactly one A", sol.Value(a0)+sol.Value(a1)+sol.Value(a2), 1.0, 1e-6)
}

func TestNativeMILPWorstStateProfitMaximization(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel(
		highs.WithTimeLimit(10*time.Second),
		highs.WithMIPRelGap(0),
		highs.WithRandomSeed(42),
	)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	if err := m.SetObjectiveSense(highs.Maximize); err != nil {
		t.Fatalf("SetObjectiveSense: %v", err)
	}

	// Portfolio-style MILP:
	// 4 assets with binary activation y[i] and integer share-step units q[i] in [0..10].
	// If active (y[i]=1): 1 <= q[i] <= 8; if inactive (y[i]=0): q[i] = 0.
	// Cardinality: 2 <= sum(y) <= 3.
	// Budget: sum(cost[i] * q[i]) <= 50.
	// Maximize worst-case profit z across 3 market states:
	//   z <= sum(payoff[s][i] * q[i]) - fixedCost[i]*y[i]  for each state s.
	costs := []float64{5, 7, 6, 8}
	fixed := []float64{2, 3, 2, 4}
	payoffs := [][]float64{
		{9, 4, 7, 11},
		{4, 10, 8, 5},
		{7, 8, 6, 9},
	}

	z, err := m.AddContinuousVar(math.Inf(-1), math.Inf(1), 1)
	if err != nil {
		t.Fatalf("AddContinuousVar z: %v", err)
	}

	const n = 4
	y := make([]highs.Var, n)
	q := make([]highs.Var, n)
	cardTerms := make([]highs.Term, n)
	budgetTerms := make([]highs.Term, n)

	for i := 0; i < n; i++ {
		y[i], err = m.AddBinaryVar(0)
		if err != nil {
			t.Fatalf("AddBinaryVar y[%d]: %v", i, err)
		}
		q[i], err = m.AddIntVar(0, 8, 0)
		if err != nil {
			t.Fatalf("AddIntVar q[%d]: %v", i, err)
		}
		// Linking: y[i] <= q[i] <= 8*y[i]
		_, _ = m.AddGE(0, highs.Term{Var: q[i], Coeff: 1}, highs.Term{Var: y[i], Coeff: -1})
		_, _ = m.AddLE(0, highs.Term{Var: q[i], Coeff: 1}, highs.Term{Var: y[i], Coeff: -8})

		cardTerms[i] = highs.Term{Var: y[i], Coeff: 1}
		budgetTerms[i] = highs.Term{Var: q[i], Coeff: costs[i]}
	}

	// Cardinality 2 <= sum(y) <= 3
	_, _ = m.AddConstraint(2, 3, cardTerms...)
	// Budget <= 50
	_, _ = m.AddLE(50, budgetTerms...)

	// Worst-state profit epigraph constraints: z - sum(payoff*q) + sum(fixed*y) <= 0
	for _, p := range payoffs {
		terms := make([]highs.Term, 0, 1+2*n)
		terms = append(terms, highs.Term{Var: z, Coeff: 1})
		for i := 0; i < n; i++ {
			terms = append(terms,
				highs.Term{Var: q[i], Coeff: -p[i]},
				highs.Term{Var: y[i], Coeff: fixed[i]},
			)
		}
		_, _ = m.AddLE(0, terms...)
	}

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve MILP: %v", err)
	}
	if !sol.IsOptimal() || !sol.HasPrimalSolution() {
		t.Fatalf("MILP status = %v, want Optimal", sol.Status)
	}

	// Verify integrality, cardinality, budget, and epigraph feasibility.
	var activeCount int
	var spent float64
	for i := 0; i < n; i++ {
		yv := math.Round(sol.Value(y[i]))
		qv := math.Round(sol.Value(q[i]))
		assertNear(t, "binary y", sol.Value(y[i]), yv, 1e-6)
		assertNear(t, "integer q", sol.Value(q[i]), qv, 1e-6)
		if yv > 0.5 {
			activeCount++
			if qv < 1 || qv > 8 {
				t.Fatalf("active asset %d has q=%v outside [1,8]", i, qv)
			}
		} else if qv != 0 {
			t.Fatalf("inactive asset %d has q=%v, want 0", i, qv)
		}
		spent += costs[i] * qv
	}
	if activeCount < 2 || activeCount > 3 {
		t.Fatalf("activeCount = %d, want in [2,3]", activeCount)
	}
	if spent > 50+1e-6 {
		t.Fatalf("budget spent = %v > 50", spent)
	}

	minStateProfit := math.Inf(1)
	for _, p := range payoffs {
		profit := 0.0
		for i := 0; i < n; i++ {
			profit += p[i]*sol.Value(q[i]) - fixed[i]*sol.Value(y[i])
		}
		if profit < minStateProfit {
			minStateProfit = profit
		}
	}
	assertNear(t, "worst-state objective", sol.Objective, minStateProfit, 1e-5)
	if sol.Objective <= 40 {
		t.Fatalf("expected strong positive worst-state profit > 40, got %v", sol.Objective)
	}
}

func TestNativeConvexQPAndPassModel(t *testing.T) {
	lib := loadNativeLibrary(t)

	// Minimize 0.5 * (2*x^2 + 2*y^2) - 4*x - 6*y = x^2 + y^2 - 4x - 6y
	// subject to: x + y <= 4, x >= 0, y >= 0.
	// Unconstrained minimum is (2, 3), which violates x+y<=4.
	// Constrained optimum on x+y=4: x = 1.5, y = 2.5, obj = 2.25 + 6.25 - 6 - 15 = -12.5.
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel QP: %v", err)
	}
	defer m.Close()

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
		t.Fatalf("PassHessian: %v", err)
	}

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve QP: %v", err)
	}
	if !sol.IsOptimal() {
		t.Fatalf("QP status = %v, want Optimal", sol.Status)
	}
	assertNear(t, "QP obj", sol.Objective, -12.5, 1e-5)
	assertNear(t, "QP x", sol.Value(x), 1.5, 1e-5)
	assertNear(t, "QP y", sol.Value(y), 2.5, 1e-5)

	// Also verify batch PassModel on the same convex QP.
	mBatch, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel PassModel: %v", err)
	}
	defer mBatch.Close()

	err = mBatch.PassModel(highs.ModelSpec{
		Sense:     highs.Minimize,
		Offset:    0,
		ColCosts:  []float64{-4, -6},
		ColLowers: []float64{0, 0},
		ColUppers: []float64{math.Inf(1), math.Inf(1)},
		RowLowers: []float64{math.Inf(-1)},
		RowUppers: []float64{4},
		A: highs.SparseMatrix{
			Format:  highs.MatrixFormatRowwise,
			Starts:  []int32{0},
			Indices: []int32{0, 1},
			Values:  []float64{1, 1},
		},
		Hessian: &highs.HessianSpec{
			Dim:     2,
			Format:  highs.HessianFormatTriangular,
			Starts:  []int32{0, 1},
			Indices: []int32{0, 1},
			Values:  []float64{2, 2},
		},
	})
	if err != nil {
		t.Fatalf("PassModel: %v", err)
	}
	solBatch, err := mBatch.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve PassModel: %v", err)
	}
	if !solBatch.IsOptimal() {
		t.Fatalf("PassModel QP status = %v, want Optimal", solBatch.Status)
	}
	assertNear(t, "PassModel QP obj", solBatch.Objective, -12.5, 1e-5)
}

func buildHardMIP(t *testing.T, lib *highs.Library, opts ...highs.ModelOption) *highs.Model {
	t.Helper()
	m, err := lib.NewModel(opts...)
	if err != nil {
		t.Fatalf("NewModel hard MIP: %v", err)
	}
	const n = 90
	vars := make([]highs.Var, n)
	for i := 0; i < n; i++ {
		v, err := m.AddBinaryVar(-float64(((i*17 + 3) % 29) + 1))
		if err != nil {
			_ = m.Close()
			t.Fatalf("AddBinaryVar: %v", err)
		}
		vars[i] = v
	}
	for r := 0; r < 12; r++ {
		terms := make([]highs.Term, n)
		var sum float64
		for i := 0; i < n; i++ {
			w := float64(((i*13 + r*31 + 7) % 41) + 1)
			terms[i] = highs.Term{Var: vars[i], Coeff: w}
			sum += w
		}
		if _, err := m.AddLE(sum*0.45, terms...); err != nil {
			_ = m.Close()
			t.Fatalf("AddLE: %v", err)
		}
	}
	return m
}

func TestNativeEdgeStatusesAndCooperativeCancel(t *testing.T) {
	lib := loadNativeLibrary(t)

	// 1. Empty model.
	t.Run("EmptyModel", func(t *testing.T) {
		m, err := lib.NewModel()
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		defer m.Close()
		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve empty: %v", err)
		}
		if sol.Status != highs.ModelStatusModelEmpty {
			t.Fatalf("empty status = %v, want ModelEmpty", sol.Status)
		}
	})

	// 2. Infeasible LP (x >= 5 and x <= 2).
	t.Run("Infeasible", func(t *testing.T) {
		m, err := lib.NewModel()
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		defer m.Close()
		x, _ := m.AddContinuousVar(0, 10, 1)
		_, _ = m.AddGE(5, highs.Term{Var: x, Coeff: 1})
		_, _ = m.AddLE(2, highs.Term{Var: x, Coeff: 1})
		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve infeasible: %v", err)
		}
		if sol.Status != highs.ModelStatusInfeasible {
			t.Fatalf("infeasible status = %v, want Infeasible", sol.Status)
		}
		if sol.HasPrimalSolution() {
			t.Fatalf("expected HasPrimalSolution=false on infeasible model")
		}
	})

	// 3. Unbounded LP (minimize -x, x >= 0).
	t.Run("Unbounded", func(t *testing.T) {
		m, err := lib.NewModel()
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		defer m.Close()
		_, _ = m.AddContinuousVar(0, math.Inf(1), -1)
		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve unbounded: %v", err)
		}
		if sol.Status != highs.ModelStatusUnbounded && sol.Status != highs.ModelStatusUnboundedOrInfeasible {
			t.Fatalf("unbounded status = %v, want Unbounded", sol.Status)
		}
	})

	// 4. TimeLimit on hard MIP without context deadline.
	t.Run("TimeLimit", func(t *testing.T) {
		m := buildHardMIP(t, lib, highs.WithTimeLimit(50*time.Millisecond), highs.WithRandomSeed(7))
		defer m.Close()
		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve TimeLimit returned unexpected error: %v", err)
		}
		if sol.Status != highs.ModelStatusTimeLimit && sol.Status != highs.ModelStatusOptimal {
			t.Fatalf("status = %v, want TimeLimit (or Optimal)", sol.Status)
		}
	})

	// 5. Cooperative context cancellation interrupts a hard MIP promptly.
	t.Run("CooperativeCancel", func(t *testing.T) {
		m := buildHardMIP(t, lib, highs.WithTimeLimit(30*time.Second), highs.WithRandomSeed(11))
		defer m.Close()

		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()

		start := time.Now()
		sol, err := m.Solve(ctx)
		elapsed := time.Since(start)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Solve cancel err = %v (status=%v), want context.Canceled", err, sol.Status)
		}
		if sol == nil || (sol.Status != highs.ModelStatusInterrupt && sol.Status != highs.ModelStatusHighsInterrupt) {
			t.Fatalf("expected Interrupt status, got %+v", sol)
		}
		if elapsed > 5*time.Second {
			t.Fatalf("cooperative cancel took too long: %v", elapsed)
		}
	})
}

func TestNativeConcurrentModelsRace(t *testing.T) {
	lib := loadNativeLibrary(t)

	const goroutines = 20
	var wg sync.WaitGroup
	errs := make(chan error, goroutines)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			m, err := lib.NewModel(highs.WithThreads(1), highs.WithRandomSeed(id+1))
			if err != nil {
				errs <- err
				return
			}
			defer m.Close()

			if id%2 == 0 {
				// Independent LP
				x, err := m.AddContinuousVar(0, math.Inf(1), 2)
				if err != nil {
					errs <- err
					return
				}
				y, err := m.AddContinuousVar(0, math.Inf(1), 3)
				if err != nil {
					errs <- err
					return
				}
				rhs := float64(4 + id)
				if _, err := m.AddGE(rhs, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1}); err != nil {
					errs <- err
					return
				}
				sol, err := m.Solve(context.Background())
				if err != nil {
					errs <- err
					return
				}
				if !sol.IsOptimal() || math.Abs(sol.Objective-2*rhs) > 1e-5 {
					errs <- errors.New("unexpected LP result in concurrent solve")
					return
				}
			} else {
				// Independent MILP (knapsack)
				if err := m.SetObjectiveSense(highs.Maximize); err != nil {
					errs <- err
					return
				}
				weights := []float64{3, 4, 5, 2, 6}
				values := []float64{4, 5, 7, 3, 9}
				terms := make([]highs.Term, len(weights))
				for i := range weights {
					v, err := m.AddBinaryVar(values[i] + float64(id%3))
					if err != nil {
						errs <- err
						return
					}
					terms[i] = highs.Term{Var: v, Coeff: weights[i]}
				}
				if _, err := m.AddLE(10, terms...); err != nil {
					errs <- err
					return
				}
				sol, err := m.Solve(context.Background())
				if err != nil {
					errs <- err
					return
				}
				if !sol.IsOptimal() || !sol.HasPrimalSolution() {
					errs <- errors.New("unexpected MILP result in concurrent solve")
					return
				}
			}
		}(g)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent native solve failed: %v", err)
	}
}

func TestNativeAutoLoadEndToEndDownload(t *testing.T) {
	if !abi.IsPlatformAccepted(runtime.GOOS, runtime.GOARCH) {
		t.Skipf("platform %s/%s not accepted", runtime.GOOS, runtime.GOARCH)
	}
	if os.Getenv("HIGHS_ALLOW_DOWNLOAD") != "1" {
		t.Skip("set HIGHS_ALLOW_DOWNLOAD=1 to run live network AutoLoad end-to-end test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	freshDir, err := os.MkdirTemp("", "highsgo-e2e-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() {
		// Loaded native libraries are never unloaded; on Windows, the OS locks
		// mapped DLL files until process exit, so ignore cleanup errors there.
		if err := os.RemoveAll(freshDir); err != nil && runtime.GOOS != "windows" {
			t.Errorf("cleanup temp dir: %v", err)
		}
	})
	lib, err := highs.AutoLoad(ctx, freshDir, highs.WithSkipSystemPaths(true))
	if err != nil {
		t.Fatalf("AutoLoad fresh download failed: %v", err)
	}
	if lib.Version() != highs.PinnedVersion() {
		t.Fatalf("loaded version = %q, want %q", lib.Version(), highs.PinnedVersion())
	}

	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 1)
	_, _ = m.AddGE(3, highs.Term{Var: x, Coeff: 1})
	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	if !sol.IsOptimal() {
		t.Fatalf("status = %v, want Optimal", sol.Status)
	}
	assertNear(t, "x", sol.Value(x), 3.0, 1e-6)
}

func TestNativeWarmStartAndBasis(t *testing.T) {
	lib := loadNativeLibrary(t)

	// 1. LP Basis extract -> modify RHS -> restore basis -> re-solve.
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel LP: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
	y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
	c1, _ := m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
	_, _ = m.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})

	sol1, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve 1: %v", err)
	}
	if !sol1.IsOptimal() || !sol1.Info.BasisValid {
		t.Fatalf("expected optimal LP with valid basis, got status=%v basisValid=%v", sol1.Status, sol1.Info.BasisValid)
	}

	basis, err := m.Basis()
	if err != nil {
		t.Fatalf("Basis: %v", err)
	}
	if len(basis.ColStatus) != 2 || len(basis.RowStatus) != 2 {
		t.Fatalf("unexpected basis dims: cols=%d rows=%d", len(basis.ColStatus), len(basis.RowStatus))
	}

	// Slightly tighten constraint c1: x + y >= 5 -> new optimum x=4, y=1, obj=11.
	if err := m.SetConstraintBounds(c1, 5, math.Inf(1)); err != nil {
		t.Fatalf("SetConstraintBounds: %v", err)
	}
	if err := m.SetBasis(basis); err != nil {
		t.Fatalf("SetBasis: %v", err)
	}
	sol2, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve 2 with basis warm start: %v", err)
	}
	if !sol2.IsOptimal() {
		t.Fatalf("Solve 2 status = %v, want Optimal", sol2.Status)
	}
	assertNear(t, "warm-started LP obj", sol2.Objective, 11.0, 1e-6)
	assertNear(t, "x", sol2.Value(x), 4.0, 1e-6)
	assertNear(t, "y", sol2.Value(y), 1.0, 1e-6)

	if err := m.SetLogicalBasis(); err != nil {
		t.Fatalf("SetLogicalBasis: %v", err)
	}
	sol3, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve 3 after SetLogicalBasis: %v", err)
	}
	assertNear(t, "logical basis LP obj", sol3.Objective, 11.0, 1e-6)

	// 2. MILP warm start via SetSparseSolution and SetSolution.
	mip, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel MILP: %v", err)
	}
	defer mip.Close()
	_ = mip.SetObjectiveSense(highs.Maximize)

	a, _ := mip.AddBinaryVar(5)
	b, _ := mip.AddBinaryVar(8)
	c, _ := mip.AddBinaryVar(4)
	_, _ = mip.AddLE(2, highs.Term{Var: a, Coeff: 1}, highs.Term{Var: b, Coeff: 1}, highs.Term{Var: c, Coeff: 1})

	// Partial primal warm start (a=1, b=1) -> optimum is 13.
	if err := mip.SetSparseSolution(
		highs.VarValue{Var: a, Value: 1},
		highs.VarValue{Var: b, Value: 1},
	); err != nil {
		t.Fatalf("SetSparseSolution: %v", err)
	}
	solMip, err := mip.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve MILP sparse warm start: %v", err)
	}
	if !solMip.IsOptimal() {
		t.Fatalf("MILP status = %v, want Optimal", solMip.Status)
	}
	assertNear(t, "MILP obj", solMip.Objective, 13.0, 1e-6)

	// Full primal warm start via SetSolution.
	if err := mip.SetSolution(highs.SolutionInput{
		ColValues: solMip.ColValues,
	}); err != nil {
		t.Fatalf("SetSolution: %v", err)
	}
	solMip2, err := mip.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve MILP SetSolution: %v", err)
	}
	assertNear(t, "MILP SetSolution obj", solMip2.Objective, 13.0, 1e-6)
}

func TestNativeFileIOAndNaming(t *testing.T) {
	lib := loadNativeLibrary(t)
	dir := t.TempDir()

	m, err := lib.NewModel(highs.WithMIPRelGap(0.01))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	if err := m.SetModelName("diet_demo"); err != nil {
		t.Fatalf("SetModelName: %v", err)
	}
	x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
	y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
	c1, _ := m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
	c2, _ := m.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})

	if err := m.SetVarName(x, "oats"); err != nil {
		t.Fatalf("SetVarName x: %v", err)
	}
	if err := m.SetVarName(y, "milk"); err != nil {
		t.Fatalf("SetVarName y: %v", err)
	}
	if err := m.SetConstraintName(c1, "protein"); err != nil {
		t.Fatalf("SetConstraintName c1: %v", err)
	}
	if err := m.SetConstraintName(c2, "calcium"); err != nil {
		t.Fatalf("SetConstraintName c2: %v", err)
	}

	if got, err := m.VarName(x); err != nil || got != "oats" {
		t.Fatalf("VarName(x) = (%q, %v), want (oats, nil)", got, err)
	}
	if got, err := m.ConstraintName(c2); err != nil || got != "calcium" {
		t.Fatalf("ConstraintName(c2) = (%q, %v), want (calcium, nil)", got, err)
	}
	if gotV, err := m.VarByName("milk"); err != nil || gotV != y {
		t.Fatalf("VarByName(milk) = (%d, %v), want (%d, nil)", gotV, err, y)
	}
	if gotC, err := m.ConstraintByName("protein"); err != nil || gotC != c1 {
		t.Fatalf("ConstraintByName(protein) = (%d, %v), want (%d, nil)", gotC, err, c1)
	}

	lpPath := filepath.Join(dir, "diet.lp")
	if err := m.WriteModel(lpPath); err != nil {
		t.Fatalf("WriteModel: %v", err)
	}
	lpBytes, err := os.ReadFile(lpPath)
	if err != nil {
		t.Fatalf("ReadFile lp: %v", err)
	}
	lpText := string(lpBytes)
	if !strings.Contains(lpText, "oats") || !strings.Contains(lpText, "milk") || !strings.Contains(lpText, "protein") {
		t.Fatalf("expected named vars/constraints in LP file:\n%s", lpText)
	}

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	assertNear(t, "orig obj", sol.Objective, 10.0, 1e-6)

	solPath := filepath.Join(dir, "diet.sol")
	prettyPath := filepath.Join(dir, "diet_pretty.sol")
	optPath := filepath.Join(dir, "options.txt")
	devPath := filepath.Join(dir, "options_dev.txt")
	if err := m.WriteSolution(solPath); err != nil {
		t.Fatalf("WriteSolution: %v", err)
	}
	if err := m.WriteSolutionPretty(prettyPath); err != nil {
		t.Fatalf("WriteSolutionPretty: %v", err)
	}
	if err := m.WriteOptions(optPath); err != nil {
		t.Fatalf("WriteOptions: %v", err)
	}
	if err := m.WriteOptionsDeviations(devPath); err != nil {
		t.Fatalf("WriteOptionsDeviations: %v", err)
	}

	// Read model and option deviations into a fresh Model and verify identical result.
	m2, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel 2: %v", err)
	}
	defer m2.Close()

	if err := m2.ReadOptions(devPath); err != nil {
		t.Fatalf("ReadOptions: %v", err)
	}
	if err := m2.ReadModel(lpPath); err != nil {
		t.Fatalf("ReadModel: %v", err)
	}
	sol2, err := m2.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve reloaded model: %v", err)
	}
	if !sol2.IsOptimal() {
		t.Fatalf("reloaded status = %v, want Optimal", sol2.Status)
	}
	assertNear(t, "reloaded obj", sol2.Objective, 10.0, 1e-6)
}

func TestNativeBatchModifyDeleteAndMemory(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	_ = m.SetObjectiveSense(highs.Maximize)

	// Build via batch AddVars + AddConstraints:
	// Maximize x + y subject to 2x + 2y <= 3, x, y in [0, 5] integer.
	// Integer optimum: x + y = 1 (obj = 1). LP relaxation: x + y = 1.5 (obj = 1.5).
	vars, err := m.AddVars(
		highs.VarSpec{Lower: 0, Upper: 5, Cost: 1, Type: highs.Integer},
		highs.VarSpec{Lower: 0, Upper: 5, Cost: 1, Type: highs.Integer},
		highs.VarSpec{Lower: 0, Upper: 5, Cost: 0, Type: highs.Continuous}, // extra var to delete later
	)
	if err != nil {
		t.Fatalf("AddVars: %v", err)
	}

	cs, err := m.AddConstraints(
		highs.ConstraintSpec{
			Lower: math.Inf(-1),
			Upper: 3,
			Terms: []highs.Term{
				{Var: vars[0], Coeff: 1},
				{Var: vars[0], Coeff: 1}, // duplicate merged to 2
				{Var: vars[1], Coeff: 2},
			},
		},
		highs.ConstraintSpec{
			Lower: math.Inf(-1),
			Upper: 100,
			Terms: []highs.Term{{Var: vars[2], Coeff: 1}},
		},
	)
	if err != nil {
		t.Fatalf("AddConstraints: %v", err)
	}

	solInt, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve integer: %v", err)
	}
	assertNear(t, "integer obj", solInt.Objective, 1.0, 1e-6)

	// ClearIntegrality relaxes MILP -> LP relaxation (obj = 1.5).
	if err := m.ClearIntegrality(); err != nil {
		t.Fatalf("ClearIntegrality: %v", err)
	}
	solLP, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve LP relaxation: %v", err)
	}
	assertNear(t, "LP relaxation obj", solLP.Objective, 1.5, 1e-6)

	// Bulk modify costs, bounds, and constraint bounds, then delete unused var & constraint.
	if err := m.SetVarsCost([]highs.Var{vars[0], vars[1]}, []float64{2, 1}); err != nil {
		t.Fatalf("SetVarsCost: %v", err)
	}
	if err := m.SetVarsBounds([]highs.Var{vars[0]}, []float64{0}, []float64{1}); err != nil {
		t.Fatalf("SetVarsBounds: %v", err)
	}
	if err := m.SetConstraintsBounds([]highs.Constraint{cs[0]}, []float64{math.Inf(-1)}, []float64{4}); err != nil {
		t.Fatalf("SetConstraintsBounds: %v", err)
	}
	if err := m.DeleteConstraints(cs[1]); err != nil {
		t.Fatalf("DeleteConstraints: %v", err)
	}
	if err := m.DeleteVars(vars[2]); err != nil {
		t.Fatalf("DeleteVars: %v", err)
	}
	if nv, _ := m.NumVars(); nv != 2 {
		t.Fatalf("NumVars = %d, want 2", nv)
	}
	if nc, _ := m.NumConstraints(); nc != 1 {
		t.Fatalf("NumConstraints = %d, want 1", nc)
	}
	// Max 2x + y s.t. 2x + 2y <= 4, x <= 1 -> x=1, y=1, obj=3.
	solMod, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve modified: %v", err)
	}
	assertNear(t, "modified obj", solMod.Objective, 3.0, 1e-6)

	// ReleaseMemory clears the model/solver state & shrinks buffers; rebuild and solve cleanly.
	if err := m.ReleaseMemory(); err != nil {
		t.Fatalf("ReleaseMemory: %v", err)
	}
	if nv, _ := m.NumVars(); nv != 0 {
		t.Fatalf("NumVars after ReleaseMemory = %d, want 0", nv)
	}
	if err := m.SetObjectiveSense(highs.Maximize); err != nil {
		t.Fatalf("SetObjectiveSense after ReleaseMemory: %v", err)
	}
	z, err := m.AddContinuousVar(0, 10, 1)
	if err != nil {
		t.Fatalf("AddContinuousVar after ReleaseMemory: %v", err)
	}
	_, _ = m.AddLE(7, highs.Term{Var: z, Coeff: 1})
	solAfterRel, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve after ReleaseMemory: %v", err)
	}
	assertNear(t, "after ReleaseMemory obj", solAfterRel.Objective, 7.0, 1e-6)

	// Test ResetThreadScheduler safely on a pinned OS thread with no active solve.
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		mThread, err := lib.NewModel()
		if err != nil {
			done <- err
			return
		}
		v, _ := mThread.AddContinuousVar(0, 5, 1)
		_, _ = mThread.AddGE(2, highs.Term{Var: v, Coeff: 1})
		_, err = mThread.Solve(context.Background())
		_ = mThread.Close()
		if err != nil {
			done <- err
			return
		}
		done <- lib.ResetThreadScheduler(false)
	}()
	if err := <-done; err != nil {
		t.Fatalf("ResetThreadScheduler on pinned OS thread failed: %v", err)
	}
}

func TestNativeIISAndFeasibilityRelaxation(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel(highs.WithIISStrategy(highs.IISStrategyFromLPRowPriority))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Infeasible LP: x >= 5 and x <= 2, plus unrelated non-conflicting constraint y <= 10.
	x, _ := m.AddContinuousVar(0, 100, 1)
	y, _ := m.AddContinuousVar(0, 100, 1)
	cGe, _ := m.AddGE(5, highs.Term{Var: x, Coeff: 1})
	cLe, _ := m.AddLE(2, highs.Term{Var: x, Coeff: 1})
	cOk, _ := m.AddLE(10, highs.Term{Var: y, Coeff: 1})

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve infeasible: %v", err)
	}
	if sol.Status != highs.ModelStatusInfeasible {
		t.Fatalf("status = %v, want Infeasible", sol.Status)
	}

	iis, err := m.IIS()
	if err != nil {
		t.Fatalf("IIS: %v", err)
	}
	if iis.IsEmpty() {
		t.Fatal("expected non-empty IIS on infeasible LP")
	}
	foundGe, foundLe, foundOk := false, false, false
	for _, c := range iis.Constraints {
		switch c.Constraint {
		case cGe:
			foundGe = true
		case cLe:
			foundLe = true
		case cOk:
			foundOk = true
		}
	}
	if !foundGe || !foundLe || foundOk {
		t.Fatalf("IIS constraints = %+v, want cGe(%d) and cLe(%d) without cOk(%d)", iis.Constraints, cGe, cLe, cOk)
	}

	// FeasibilityRelaxation: forbid bound violations, penalize RHS violations with weight 1.
	// HiGHS populates the relaxed primal solution (x in [2, 5]) while preserving
	// the original model's ModelStatus (Infeasible).
	relSol, err := m.FeasibilityRelaxation(context.Background(), highs.FeasibilityRelaxationSpec{
		GlobalLowerPenalty: -1,
		GlobalUpperPenalty: -1,
		GlobalRHSPenalty:   1,
	})
	if err != nil {
		t.Fatalf("FeasibilityRelaxation: %v", err)
	}
	if !relSol.HasPrimalSolution() {
		t.Fatalf("FeasibilityRelaxation expected HasPrimalSolution=true, got %+v", relSol)
	}
	if relSol.Value(x) < 2-1e-5 || relSol.Value(x) > 5+1e-5 {
		t.Fatalf("relaxed x = %v, want in [2, 5]", relSol.Value(x))
	}
}

func TestNativePrimalAndDualRays(t *testing.T) {
	lib := loadNativeLibrary(t)

	// 1. DualRay & DualUnboundednessDirection on infeasible LP.
	mInf, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel infeasible: %v", err)
	}
	defer mInf.Close()
	x, _ := mInf.AddContinuousVar(0, 10, 1)
	_, _ = mInf.AddGE(5, highs.Term{Var: x, Coeff: 1})
	_, _ = mInf.AddLE(2, highs.Term{Var: x, Coeff: 1})
	solInf, err := mInf.Solve(context.Background())
	if err != nil || solInf.Status != highs.ModelStatusInfeasible {
		t.Fatalf("Solve infeasible = (%+v, %v)", solInf, err)
	}

	dualRay, hasDual, err := mInf.DualRay()
	if err != nil {
		t.Fatalf("DualRay: %v", err)
	}
	if !hasDual || len(dualRay) != 2 {
		t.Fatalf("DualRay = (%v, %v), want hasDual=true len=2", dualRay, hasDual)
	}
	if math.Abs(dualRay[0])+math.Abs(dualRay[1]) < 1e-6 {
		t.Fatalf("expected non-zero dual ray, got %v", dualRay)
	}

	if _, _, err := mInf.DualUnboundednessDirection(); err != nil {
		t.Fatalf("DualUnboundednessDirection: %v", err)
	}

	// 2. PrimalRay on unbounded LP (with presolve off and a constraint so simplex produces the ray).
	mUnb, err := lib.NewModel(highs.WithPresolve("off"))
	if err != nil {
		t.Fatalf("NewModel unbounded: %v", err)
	}
	defer mUnb.Close()
	u, _ := mUnb.AddContinuousVar(0, math.Inf(1), -1)
	v, _ := mUnb.AddContinuousVar(0, math.Inf(1), -1)
	_, _ = mUnb.AddGE(1, highs.Term{Var: u, Coeff: 1}, highs.Term{Var: v, Coeff: 1})
	solUnb, err := mUnb.Solve(context.Background())
	if err != nil || (solUnb.Status != highs.ModelStatusUnbounded && solUnb.Status != highs.ModelStatusUnboundedOrInfeasible) {
		t.Fatalf("Solve unbounded = (%+v, %v)", solUnb, err)
	}

	primalRay, hasPrimal, err := mUnb.PrimalRay()
	if err != nil {
		t.Fatalf("PrimalRay: %v", err)
	}
	if !hasPrimal || len(primalRay) != 2 || primalRay[0]+primalRay[1] <= 0 {
		t.Fatalf("PrimalRay = (%v, %v), want positive ray along (u, v)", primalRay, hasPrimal)
	}
}

func TestNativeMultiObjectiveLexicographic(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Feasible region: x + y <= 10, x, y in [0, 10].
	// Priority 2 (higher): maximize x + y  (weight = -1, coeffs = [1, 1], optimal value = 10 on line x+y=10).
	// Priority 1 (lower):  minimize x      (weight = +1, coeffs = [1, 0], breaks tie to x=0, y=10).
	x, _ := m.AddContinuousVar(0, 10, 0)
	y, _ := m.AddContinuousVar(0, 10, 0)
	_, _ = m.AddLE(10, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})

	err = m.SetLinearObjectives(
		highs.LinearObjective{
			Weight:       -1,
			Offset:       0,
			Coeffs:       []float64{1, 1},
			AbsTolerance: 0,
			RelTolerance: 0,
			Priority:     2,
		},
		highs.LinearObjective{
			Weight:       1,
			Offset:       0,
			Coeffs:       []float64{1, 0},
			AbsTolerance: 0,
			RelTolerance: 0,
			Priority:     1,
		},
	)
	if err != nil {
		t.Fatalf("SetLinearObjectives: %v", err)
	}

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve multi-objective: %v", err)
	}
	if !sol.IsOptimal() {
		t.Fatalf("multi-objective status = %v, want Optimal", sol.Status)
	}
	assertNear(t, "lex x", sol.Value(x), 0.0, 1e-6)
	assertNear(t, "lex y", sol.Value(y), 10.0, 1e-6)

	// ClearLinearObjectives restores normal single-objective optimization (min 5x + 1y -> x=0, y=0).
	if err := m.ClearLinearObjectives(); err != nil {
		t.Fatalf("ClearLinearObjectives: %v", err)
	}
	if err := m.SetVarsCost([]highs.Var{x, y}, []float64{5, 1}); err != nil {
		t.Fatalf("SetVarsCost: %v", err)
	}
	solSingle, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("Solve after ClearLinearObjectives: %v", err)
	}
	assertNear(t, "single-obj", solSingle.Objective, 0.0, 1e-6)
}

func TestNativeUserCallbacks(t *testing.T) {
	lib := loadNativeLibrary(t)

	// 1. Logging callback (explicit output_flag=true + log_to_console=false keeps stdout quiet).
	t.Run("LoggingStream", func(t *testing.T) {
		m, err := lib.NewModel(highs.WithOutputFlag(true))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		defer m.Close()
		if err := m.SetOptionBool("log_to_console", false); err != nil {
			t.Fatalf("SetOptionBool log_to_console: %v", err)
		}

		x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
		y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
		_, _ = m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})

		var mu sync.Mutex
		var logs []string
		err = m.SetCallback(func(ev highs.CallbackEvent, _ *highs.CallbackAction) {
			if ev.Type == highs.CallbackLogging && ev.Message != "" {
				mu.Lock()
				logs = append(logs, ev.Message)
				mu.Unlock()
			}
		}, highs.CallbackLogging)
		if err != nil {
			t.Fatalf("SetCallback: %v", err)
		}

		sol, err := m.Solve(context.Background())
		if err != nil || !sol.IsOptimal() {
			t.Fatalf("Solve with logging callback = (%+v, %v)", sol, err)
		}
		mu.Lock()
		nLogs := len(logs)
		mu.Unlock()
		if nLogs == 0 {
			t.Fatal("expected CallbackLogging to receive at least one log line")
		}
	})

	// 2. MIP progress callback + user action.Interrupt().
	t.Run("MIPInterruptViaCallback", func(t *testing.T) {
		m := buildHardMIP(t, lib, highs.WithTimeLimit(30*time.Second), highs.WithRandomSeed(19))
		defer m.Close()

		var mu sync.Mutex
		var calls int
		var sawPositiveTime bool
		err := m.SetCallback(func(ev highs.CallbackEvent, action *highs.CallbackAction) {
			mu.Lock()
			calls++
			if ev.RunningTime >= 0 {
				sawPositiveTime = true
			}
			mu.Unlock()
			action.Interrupt()
		}, highs.CallbackMipInterrupt, highs.CallbackMipImprovingSolution)
		if err != nil {
			t.Fatalf("SetCallback: %v", err)
		}

		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve interrupted by user callback returned error: %v", err)
		}
		if sol.Status != highs.ModelStatusInterrupt && sol.Status != highs.ModelStatusHighsInterrupt {
			t.Fatalf("status = %v, want Interrupt", sol.Status)
		}
		mu.Lock()
		gotCalls := calls
		gotTime := sawPositiveTime
		mu.Unlock()
		if gotCalls == 0 || !gotTime {
			t.Fatalf("expected callback invocations with telemetry, got calls=%d time=%v", gotCalls, gotTime)
		}
	})

	// 3. Panic inside user callback is safely recovered at FFI boundary,
	//    tears down cleanly, unlocks Model, and re-panics safely in Go.
	t.Run("PanicRecoveryAcrossFFI", func(t *testing.T) {
		m := buildHardMIP(t, lib, highs.WithTimeLimit(30*time.Second), highs.WithRandomSeed(23))
		defer m.Close()

		if err := m.SetCallback(func(highs.CallbackEvent, *highs.CallbackAction) {
			panic("user callback boom")
		}, highs.CallbackMipInterrupt); err != nil {
			t.Fatalf("SetCallback: %v", err)
		}

		var caught any
		func() {
			defer func() {
				caught = recover()
			}()
			_, _ = m.Solve(context.Background())
		}()

		if caught != "user callback boom" {
			t.Fatalf("recovered panic = %v, want %q", caught, "user callback boom")
		}

		// Verify Model mutex was released and model remains usable after callback panic.
		if err := m.ClearCallback(); err != nil {
			t.Fatalf("ClearCallback after panic: %v", err)
		}
		if err := m.SetTimeLimit(20 * time.Millisecond); err != nil {
			t.Fatalf("SetTimeLimit after panic: %v", err)
		}
		if _, err := m.Solve(context.Background()); err != nil {
			t.Fatalf("Solve after panic recovery failed: %v", err)
		}
	})
}

type nativeDiagProductOracle struct {
	diag []float64
}

func (o nativeDiagProductOracle) Product(x []float64) ([]float64, error) {
	out := make([]float64, len(x))
	for i := range x {
		out[i] = o.diag[i] * x[i]
	}
	return out, nil
}

type nativeDiagFullOracle struct {
	nativeDiagProductOracle
}

func (o nativeDiagFullOracle) Entry(i, j int) (float64, error) {
	if i == j {
		return o.diag[i], nil
	}
	return 0, nil
}

func (o nativeDiagFullOracle) Column(col int) ([]int32, []float64, error) {
	return []int32{int32(col)}, []float64{o.diag[col]}, nil
}

func TestNativeRangingAndBasisOperations(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Minimize 2x + 3y s.t. x + y >= 4, x + 2y >= 6, x, y >= 0.
	// Optimum: x = 2, y = 2, obj = 10. Both constraints tight, x & y basic.
	x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
	y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
	_, _ = m.AddExprGE(highs.NewExpr().AddVar(x).AddVar(y), 4)
	_, _ = m.AddExprGE(highs.NewExpr().Add(1, x).Add(2, y), 6)

	sol, err := m.Solve(context.Background())
	if err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve LP = (%+v, %v)", sol, err)
	}
	assertNear(t, "LP obj", sol.Objective, 10.0, 1e-6)

	// Ranging: cost of x can move within [1.5, 3.0] without changing basis.
	rng, err := m.Ranging()
	if err != nil {
		t.Fatalf("Ranging: %v", err)
	}
	assertNear(t, "x cost down", rng.ColCostDown.Value[x], 1.5, 1e-5)
	assertNear(t, "x cost up", rng.ColCostUp.Value[x], 3.0, 1e-5)

	// Basis matrix operations: B = [[1, 1], [1, 2]] (or column-permuted), B * [2, 2]^T = [4, 6]^T.
	basicVars, err := m.BasicVariables()
	if err != nil || len(basicVars) != 2 {
		t.Fatalf("BasicVariables = (%v, %v)", basicVars, err)
	}
	solVec, err := m.BasisSolve([]float64{4, 6})
	if err != nil || len(solVec.Values) != 2 {
		t.Fatalf("BasisSolve = (%+v, %v)", solVec, err)
	}
	assertNear(t, "BasisSolve[0]", solVec.Values[0], 2.0, 1e-6)
	assertNear(t, "BasisSolve[1]", solVec.Values[1], 2.0, 1e-6)

	if _, err := m.BasisInverseRow(0); err != nil {
		t.Fatalf("BasisInverseRow: %v", err)
	}
	if _, err := m.BasisInverseCol(0); err != nil {
		t.Fatalf("BasisInverseCol: %v", err)
	}
	if _, err := m.BasisTransposeSolve([]float64{2, 3}); err != nil {
		t.Fatalf("BasisTransposeSolve: %v", err)
	}
	if _, err := m.ReducedRow(0); err != nil {
		t.Fatalf("ReducedRow: %v", err)
	}
	if _, err := m.ReducedColumn(0); err != nil {
		t.Fatalf("ReducedColumn: %v", err)
	}

	// Scaling keeps optimum equivalent (doubling x column halves x value, same obj).
	if err := m.ScaleVar(x, 2.0); err != nil {
		t.Fatalf("ScaleVar: %v", err)
	}
	if err := m.ScaleConstraint(0, 0.5); err != nil {
		t.Fatalf("ScaleConstraint: %v", err)
	}
	solScaled, err := m.Solve(context.Background())
	if err != nil || !solScaled.IsOptimal() {
		t.Fatalf("Solve scaled = (%+v, %v)", solScaled, err)
	}
	assertNear(t, "scaled obj", solScaled.Objective, 10.0, 1e-6)
}

func TestNativePresolvePostsolveCrossoverAndReadback(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	_ = m.SetObjectiveSense(highs.Maximize)
	_ = m.SetObjectiveOffset(5.0)
	x, _ := m.AddIntVar(0, 5, 3)
	y, _ := m.AddContinuousVar(0, 5, 2)
	_ = m.SetVarName(x, "x_int")
	_ = m.SetVarName(y, "y_cont")
	c1, _ := m.AddLE(7, highs.Term{Var: x, Coeff: 2}, highs.Term{Var: y, Coeff: 1})
	_ = m.SetConstraintName(c1, "cap")

	if s, err := m.ObjectiveSense(); err != nil || s != highs.Maximize {
		t.Fatalf("ObjectiveSense = (%v, %v)", s, err)
	}
	if off, err := m.ObjectiveOffset(); err != nil || off != 5.0 {
		t.Fatalf("ObjectiveOffset = (%v, %v)", off, err)
	}
	if vt, err := m.VarType(x); err != nil || vt != highs.Integer {
		t.Fatalf("VarType(x) = (%v, %v)", vt, err)
	}

	modelSpec, err := m.Model(highs.MatrixFormatColwise)
	if err != nil || len(modelSpec.ColCosts) != 2 || len(modelSpec.Integrality) != 2 || modelSpec.Integrality[0] != highs.Integer {
		t.Fatalf("Model readback = (%+v, %v)", modelSpec, err)
	}
	lpSpec, err := m.LP(highs.MatrixFormatRowwise)
	if err != nil || len(lpSpec.RowUppers) != 1 || lpSpec.RowUppers[0] != 7 {
		t.Fatalf("LP readback = (%+v, %v)", lpSpec, err)
	}

	if err := m.Presolve(); err != nil {
		t.Fatalf("Presolve: %v", err)
	}
	if _, err := m.PresolvedLP(highs.MatrixFormatColwise); err != nil {
		t.Fatalf("PresolvedLP: %v", err)
	}

	sol, err := m.Solve(context.Background())
	if err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve MILP = (%+v, %v)", sol, err)
	}
	fixedLP, err := m.FixedLP(highs.MatrixFormatColwise)
	if err != nil || len(fixedLP.ColLowers) != 2 {
		t.Fatalf("FixedLP = (%+v, %v)", fixedLP, err)
	}
	// Integer var x must be fixed (lower == upper == optimal x) in FixedLP.
	assertNear(t, "FixedLP x lower", fixedLP.ColLowers[0], sol.Value(x), 1e-6)
	assertNear(t, "FixedLP x upper", fixedLP.ColUppers[0], sol.Value(x), 1e-6)

	// Crossover on a continuous LP from primal solution produces valid basis.
	mLP, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel LP crossover: %v", err)
	}
	defer mLP.Close()
	a, _ := mLP.AddContinuousVar(0, math.Inf(1), 2)
	b, _ := mLP.AddContinuousVar(0, math.Inf(1), 3)
	_, _ = mLP.AddGE(4, highs.Term{Var: a, Coeff: 1}, highs.Term{Var: b, Coeff: 1})
	_, _ = mLP.AddGE(6, highs.Term{Var: a, Coeff: 1}, highs.Term{Var: b, Coeff: 2})
	if err := mLP.Crossover([]float64{2, 2}, nil, nil); err != nil {
		t.Fatalf("Crossover: %v", err)
	}
	if basis, err := mLP.Basis(); err != nil || len(basis.ColStatus) != 2 {
		t.Fatalf("Basis after Crossover = (%+v, %v)", basis, err)
	}
}

func TestNativeHessianOracleQP(t *testing.T) {
	lib := loadNativeLibrary(t)

	// Minimize 0.5 * (2*x^2 + 2*y^2) - 4*x - 6*y s.t. x + y <= 4, x, y >= 0.
	// Optimum: x = 1.5, y = 2.5, obj = -12.5.
	for _, tc := range []struct {
		name   string
		oracle highs.HessianOracle
	}{
		{"ProductOnly", nativeDiagProductOracle{diag: []float64{2, 2}}},
		{"ProductEntryColumn", nativeDiagFullOracle{nativeDiagProductOracle{diag: []float64{2, 2}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := lib.NewModel()
			if err != nil {
				t.Fatalf("NewModel: %v", err)
			}
			defer m.Close()

			x, _ := m.AddContinuousVar(0, math.Inf(1), -4)
			y, _ := m.AddContinuousVar(0, math.Inf(1), -6)
			_, _ = m.AddLE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})

			if err := m.PassHessianOracle(2, tc.oracle); err != nil {
				t.Fatalf("PassHessianOracle: %v", err)
			}
			if err := m.CheckHessianOracle(); err != nil {
				t.Fatalf("CheckHessianOracle: %v", err)
			}

			sol, err := m.Solve(context.Background())
			if err != nil || !sol.IsOptimal() {
				t.Fatalf("Solve QP oracle = (%+v, %v)", sol, err)
			}
			assertNear(t, "QP oracle obj", sol.Objective, -12.5, 1e-5)
			assertNear(t, "QP oracle x", sol.Value(x), 1.5, 1e-5)
			assertNear(t, "QP oracle y", sol.Value(y), 2.5, 1e-5)
		})
	}
}

func TestNativeOptionIntrospectionAndGitHash(t *testing.T) {
	lib := loadNativeLibrary(t)
	if lib.Version() != "1.16.1" {
		t.Fatalf("Library.Version() = %q, want 1.16.1", lib.Version())
	}
	// Official Highs.Native 1.16.1 Linux builds omit git metadata and return "".
	t.Logf("Library.GitHash() = %q", lib.GitHash())
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if lib.GitHash() == "" {
			t.Fatal("expected non-empty Library.GitHash() on darwin/windows")
		}
	}
	if n, err := lib.ThreadSchedulerNumThreads(); err != nil || n < 0 {
		t.Fatalf("ThreadSchedulerNumThreads() = (%d, %v), want >= 0", n, err)
	}

	m, err := lib.NewModel(highs.WithTimeLimit(12 * time.Second))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	n, err := m.NumOptions()
	if err != nil || n <= 10 {
		t.Fatalf("NumOptions = (%d, %v), want > 10", n, err)
	}
	if ot, err := m.OptionType("time_limit"); err != nil || ot != highs.OptionTypeDouble {
		t.Fatalf("OptionType(time_limit) = (%v, %v)", ot, err)
	}
	if bv, err := m.BoolOptionValues("output_flag"); err != nil || bv.Current || !bv.Default {
		t.Fatalf("BoolOptionValues(output_flag) = (%+v, %v)", bv, err)
	}
	if iv, err := m.IntOptionValues("threads"); err != nil || iv.Current != 1 {
		t.Fatalf("IntOptionValues(threads) = (%+v, %v)", iv, err)
	}
	if dv, err := m.DoubleOptionValues("time_limit"); err != nil || math.Abs(dv.Current-12.0) > 1e-9 {
		t.Fatalf("DoubleOptionValues(time_limit) = (%+v, %v)", dv, err)
	}
	if sv, err := m.StringOptionValues("presolve"); err != nil || sv.Default == "" {
		t.Fatalf("StringOptionValues(presolve) = (%+v, %v)", sv, err)
	}

	if err := m.ResetOptions(); err != nil {
		t.Fatalf("ResetOptions: %v", err)
	}
	if dv, err := m.DoubleOptionValues("time_limit"); err != nil || dv.Current != dv.Default {
		t.Fatalf("after ResetOptions time_limit = %+v, want Current == Default", dv)
	}
}

func TestNativeP3Utilities(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Build an infeasible LP so we can verify IISLP alongside partial readbacks.
	x, _ := m.AddContinuousVar(0, 10, 2)
	y, _ := m.AddContinuousVar(1, 20, 3)
	z, _ := m.AddContinuousVar(0, 5, 4)
	c0, _ := m.AddGE(8, highs.Term{Var: x, Coeff: 1})
	c1, _ := m.AddLE(3, highs.Term{Var: x, Coeff: 1})
	c2, _ := m.AddLE(15, highs.Term{Var: y, Coeff: 1}, highs.Term{Var: z, Coeff: 2})

	// Matrix orientation helpers.
	if err := m.EnsureRowwise(); err != nil {
		t.Fatalf("EnsureRowwise: %v", err)
	}
	if err := m.EnsureColwise(); err != nil {
		t.Fatalf("EnsureColwise: %v", err)
	}

	// Partial column & row readbacks.
	vr, err := m.VarsByRange(x, y)
	if err != nil {
		t.Fatalf("VarsByRange: %v", err)
	}
	if len(vr.Vars) != 2 || vr.Vars[0] != x || vr.Vars[1] != y || vr.Costs[0] != 2 || vr.Costs[1] != 3 || vr.Lowers[1] != 1 || len(vr.A.Values) != 3 {
		t.Fatalf("unexpected VarsByRange: %+v", vr)
	}

	vs, err := m.VarsBySet(z, x, z) // unsorted + duplicate
	if err != nil {
		t.Fatalf("VarsBySet: %v", err)
	}
	if len(vs.Vars) != 2 || vs.Vars[0] != x || vs.Vars[1] != z || vs.Costs[0] != 2 || vs.Costs[1] != 4 || len(vs.A.Values) != 3 {
		t.Fatalf("unexpected VarsBySet: %+v", vs)
	}

	cr, err := m.ConstraintsByRange(c0, c2)
	if err != nil {
		t.Fatalf("ConstraintsByRange: %v", err)
	}
	if len(cr.Constraints) != 3 || cr.Constraints[1] != c1 || cr.Lowers[0] != 8 || cr.Uppers[1] != 3 || cr.Uppers[2] != 15 || len(cr.A.Values) != 4 {
		t.Fatalf("unexpected ConstraintsByRange: %+v", cr)
	}

	cs, err := m.ConstraintsBySet(c2, c0, c2)
	if err != nil {
		t.Fatalf("ConstraintsBySet: %v", err)
	}
	if len(cs.Constraints) != 2 || cs.Constraints[0] != c0 || cs.Constraints[1] != c2 || len(cs.A.Values) != 3 {
		t.Fatalf("unexpected ConstraintsBySet: %+v", cs)
	}

	// Compute IIS and extract the minimal conflicting sub-LP via IISLP.
	if err := m.SetIISStrategy(highs.IISStrategyFromLPRowPriority); err != nil {
		t.Fatalf("SetIISStrategy: %v", err)
	}
	iis, err := m.IIS()
	if err != nil || iis.IsEmpty() {
		t.Fatalf("IIS = (%+v, %v), want non-empty", iis, err)
	}
	iisCol, err := m.IISLP(highs.MatrixFormatColwise)
	if err != nil {
		t.Fatalf("IISLP(Colwise): %v", err)
	}
	if len(iisCol.ColCosts) == 0 || len(iisCol.RowLowers) == 0 || len(iisCol.A.Values) == 0 {
		t.Fatalf("expected non-empty IISLP(Colwise), got %+v", iisCol)
	}
	iisRow, err := m.IISLP(highs.MatrixFormatRowwise)
	if err != nil {
		t.Fatalf("IISLP(Rowwise): %v", err)
	}
	if len(iisRow.RowLowers) != len(iisCol.RowLowers) || len(iisRow.A.Values) != len(iisCol.A.Values) {
		t.Fatalf("IISLP rowwise vs colwise mismatch: %+v vs %+v", iisRow, iisCol)
	}

	// Solve a clean feasible model to verify generic InfoType / InfoInt / InfoInt64 / InfoFloat + SetOptionValue.
	m2, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel m2: %v", err)
	}
	defer m2.Close()

	if err := m2.SetOptionValue("output_flag", "false"); err != nil {
		t.Fatalf("SetOptionValue(output_flag): %v", err)
	}
	if err := m2.SetOptionValue("random_seed", "42"); err != nil {
		t.Fatalf("SetOptionValue(random_seed): %v", err)
	}
	if err := m2.SetOptionValue("time_limit", "15.5"); err != nil {
		t.Fatalf("SetOptionValue(time_limit): %v", err)
	}
	if err := m2.SetOptionValue("presolve", "on"); err != nil {
		t.Fatalf("SetOptionValue(presolve): %v", err)
	}
	if seed, err := m2.GetOptionInt("random_seed"); err != nil || seed != 42 {
		t.Fatalf("random_seed after SetOptionValue = (%d, %v)", seed, err)
	}
	if tl, err := m2.GetOptionFloat("time_limit"); err != nil || math.Abs(tl-15.5) > 1e-9 {
		t.Fatalf("time_limit after SetOptionValue = (%v, %v)", tl, err)
	}

	u, _ := m2.AddContinuousVar(0, math.Inf(1), 2)
	v, _ := m2.AddContinuousVar(0, math.Inf(1), 3)
	_, _ = m2.AddGE(4, highs.Term{Var: u, Coeff: 1}, highs.Term{Var: v, Coeff: 1})
	sol, err := m2.Solve(context.Background())
	if err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve m2 = (%+v, %v)", sol, err)
	}

	if it, err := m2.InfoType("simplex_iteration_count"); err != nil || it != highs.InfoTypeInt {
		t.Fatalf("InfoType(simplex_iteration_count) = (%v, %v)", it, err)
	}
	if it, err := m2.InfoType("mip_node_count"); err != nil || it != highs.InfoTypeInt64 {
		t.Fatalf("InfoType(mip_node_count) = (%v, %v)", it, err)
	}
	if it, err := m2.InfoType("objective_function_value"); err != nil || it != highs.InfoTypeDouble {
		t.Fatalf("InfoType(objective_function_value) = (%v, %v)", it, err)
	}
	if _, err := m2.InfoInt("simplex_iteration_count"); err != nil {
		t.Fatalf("InfoInt: %v", err)
	}
	if nodes, err := m2.InfoInt64("mip_node_count"); err != nil || nodes != -1 {
		t.Fatalf("InfoInt64(mip_node_count) on LP = (%d, %v), want -1", nodes, err)
	}
	if obj, err := m2.InfoFloat("objective_function_value"); err != nil {
		t.Fatalf("InfoFloat: %v", err)
	} else {
		assertNear(t, "InfoFloat objective", obj, 8.0, 1e-6)
	}

	// Verify CallbackPdlpInterrupt registration & solve cleanly on v1.16.1.
	if err := m2.SetCallback(func(highs.CallbackEvent, *highs.CallbackAction) {}, highs.CallbackPdlpInterrupt); err != nil {
		t.Fatalf("SetCallback(CallbackPdlpInterrupt): %v", err)
	}
	if sol, err := m2.Solve(context.Background()); err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve with CallbackPdlpInterrupt = (%+v, %v)", sol, err)
	}
}

func TestNativeCutPoolCallback(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel(highs.WithRandomSeed(1))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Build a binary multi-knapsack MILP with a non-zero root integrality gap
	// so HiGHS completes root-node cut separation and fires CallbackMipGetCutPool
	// before branching (tiny instances that close the gap at the root return early).
	const numItems = 24
	const numKnapsacks = 6
	vars := make([]highs.Var, numItems)
	for i := 0; i < numItems; i++ {
		profit := float64(17 + (i*13)%29)
		v, err := m.AddBinaryVar(profit)
		if err != nil {
			t.Fatalf("AddBinaryVar(%d): %v", i, err)
		}
		vars[i] = v
	}
	_ = m.SetObjectiveSense(highs.Maximize)

	for k := 0; k < numKnapsacks; k++ {
		expr := highs.NewExpr()
		totalW := 0.0
		for i, v := range vars {
			w := float64(7 + ((i+1)*(k+3)*11)%31)
			expr.Add(w, v)
			totalW += w
		}
		_, _ = m.AddExprLE(expr, math.Floor(totalW*0.42))
	}
	_ = m.SetOptionString("presolve", "off")
	_ = m.SetOptionFloat("mip_heuristic_effort", 0)
	_ = m.SetTimeLimit(5 * time.Second)

	var (
		gotEvent bool
		savedCP  *highs.CutPool
	)
	if err := m.SetCallback(func(ev highs.CallbackEvent, act *highs.CallbackAction) {
		if ev.Type == highs.CallbackMipGetCutPool {
			gotEvent = true
			savedCP = ev.CutPool
			// Must be a safe no-op (never trip HiGHS's !interrupt invariant).
			act.Interrupt()
		}
	}, highs.CallbackMipGetCutPool); err != nil {
		t.Fatalf("SetCallback: %v", err)
	}

	sol, err := m.Solve(context.Background())
	if err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve MILP = (%+v, %v)", sol, err)
	}
	// Close model before reading savedCP to verify Go-owned snapshot lifetime.
	_ = m.Close()

	if !gotEvent || savedCP == nil {
		t.Fatalf("expected CallbackMipGetCutPool to fire with non-nil CutPool (gotEvent=%v)", gotEvent)
	}
	t.Logf("CallbackMipGetCutPool: NumCols=%d NumCuts=%d NumNz=%d", savedCP.NumCols, savedCP.NumCuts, len(savedCP.Values))
	if savedCP.NumCols <= 0 {
		t.Fatalf("CutPool.NumCols = %d, want > 0", savedCP.NumCols)
	}
	if savedCP.NumCuts > 0 {
		if len(savedCP.Starts) != savedCP.NumCuts+1 || int(savedCP.Starts[savedCP.NumCuts]) != len(savedCP.Values) {
			t.Fatalf("invalid CSR Starts: len=%d numCuts=%d numNz=%d", len(savedCP.Starts), savedCP.NumCuts, len(savedCP.Values))
		}
		terms, lo, hi, ok := savedCP.Cut(0)
		if !ok || len(terms) == 0 || lo > hi {
			t.Fatalf("Cut(0) = (%+v, %v, %v, %v)", terms, lo, hi, ok)
		}
	}
}

func TestNativeQuadExprObjective(t *testing.T) {
	lib := loadNativeLibrary(t)
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Minimize (x - 1.5)^2 + (y - 2.5)^2 + x*y + 3
	// subject to x + y <= 4, x >= 0, y >= 0.
	// Using AddSquaredLinExpr + AddQuad + AddConst.
	// Unconstrained gradient:
	//   d/dx = 2(x - 1.5) + y = 2x + y - 3 = 0
	//   d/dy = 2(y - 2.5) + x = x + 2y - 5 = 0
	// Solving: 3x = 1 => x = 1/3, y = 7/3 (x+y = 8/3 <= 4, feasible!)
	// Objective at (1/3, 7/3):
	//   (1/3 - 3/2)^2 + (7/3 - 5/2)^2 + (1/3)*(7/3) + 3
	//   = (-7/6)^2 + (-1/6)^2 + 7/9 + 3
	//   = 49/36 + 1/36 + 28/36 + 108/36 = 186/36 = 31/6 = 5.166666...
	x, _ := m.AddContinuousVar(0, math.Inf(1), 0)
	y, _ := m.AddContinuousVar(0, math.Inf(1), 0)
	_, _ = m.AddExprLE(highs.NewExpr().AddVar(x).AddVar(y), 4)

	qObj := highs.NewQuadExpr().
		AddSquaredLinExpr(1, highs.NewExpr().AddVar(x).AddConst(-1.5)).
		AddSquaredLinExpr(1, highs.NewExpr().AddVar(y).AddConst(-2.5)).
		AddQuad(0.4, x, y).
		AddQuad(0.6, y, x). // symmetric cross-term folds to 1.0 * x * y
		AddConst(3)

	if err := m.SetQuadObjective(qObj, highs.Minimize); err != nil {
		t.Fatalf("SetQuadObjective(Minimize): %v", err)
	}
	sol, err := m.Solve(context.Background())
	if err != nil || !sol.IsOptimal() {
		t.Fatalf("Solve QP Minimize = (%+v, %v)", sol, err)
	}
	assertNear(t, "QP min x", sol.Value(x), 1.0/3.0, 1e-5)
	assertNear(t, "QP min y", sol.Value(y), 7.0/3.0, 1e-5)
	assertNear(t, "QP min obj", sol.Objective, 31.0/6.0, 1e-5)

	// Switch to concave Maximize: -(x - 1)^2 - (y - 2)^2 + 10 => optimum at (1, 2), obj = 10.
	qMax := highs.NewQuadExpr().
		AddSquaredLinExpr(-1, highs.NewExpr().AddVar(x).AddConst(-1)).
		AddSquaredLinExpr(-1, highs.NewExpr().AddVar(y).AddConst(-2)).
		AddConst(10)
	if err := m.SetQuadObjective(qMax, highs.Maximize); err != nil {
		t.Fatalf("SetQuadObjective(Maximize): %v", err)
	}
	solMax, err := m.Solve(context.Background())
	if err != nil || !solMax.IsOptimal() {
		t.Fatalf("Solve QP Maximize = (%+v, %v)", solMax, err)
	}
	assertNear(t, "QP max x", solMax.Value(x), 1.0, 1e-5)
	assertNear(t, "QP max y", solMax.Value(y), 2.0, 1e-5)
	assertNear(t, "QP max obj", solMax.Objective, 10.0, 1e-5)

	// Switch back to pure linear objective via SetExprObjective (clears Hessian):
	// Maximize 2x + 5y + 1 s.t. x + y <= 4, x,y >= 0 => (0, 4), obj = 21.
	if err := m.SetExprObjective(highs.NewExpr().Add(2, x).Add(5, y).AddConst(1), highs.Maximize); err != nil {
		t.Fatalf("SetExprObjective: %v", err)
	}
	solLin, err := m.Solve(context.Background())
	if err != nil || !solLin.IsOptimal() {
		t.Fatalf("Solve LP after SetExprObjective = (%+v, %v)", solLin, err)
	}
	assertNear(t, "LP x", solLin.Value(x), 0.0, 1e-5)
	assertNear(t, "LP y", solLin.Value(y), 4.0, 1e-5)
	assertNear(t, "LP obj", solLin.Objective, 21.0, 1e-5)
}

func TestNativeHiPOExtras(t *testing.T) {
	lib := loadNativeLibrary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if nativeExtrasErr != nil {
		t.Fatalf("HiPO extras initialization failed: %v", nativeExtrasErr)
	}
	if !nativeExtrasReady {
		t.Skip("libhighs_extras not installed locally; set HIGHS_EXTRAS_PATH or HIGHS_ALLOW_DOWNLOAD=1 to run HiPO tests")
	}

	// 1. Solve a continuous LP using HiPO interior-point solver.
	mLP, err := lib.NewModel(highs.WithSolver("hipo"))
	if err != nil {
		t.Fatalf("NewModel(hipo LP): %v", err)
	}
	defer mLP.Close()

	x, _ := mLP.AddContinuousVar(0, math.Inf(1), 2)
	y, _ := mLP.AddContinuousVar(0, math.Inf(1), 3)
	_, _ = mLP.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
	_, _ = mLP.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})

	solLP, err := mLP.Solve(ctx)
	if err != nil || !solLP.IsOptimal() {
		t.Fatalf("HiPO LP Solve = (%+v, %v)", solLP, err)
	}
	assertNear(t, "HiPO LP obj", solLP.Objective, 10.0, 1e-5)
	assertNear(t, "HiPO LP x", solLP.Value(x), 2.0, 1e-5)
	assertNear(t, "HiPO LP y", solLP.Value(y), 2.0, 1e-5)

	// 2. Solve a maximization concave QP using HiPO (new in HiGHS v1.16.1).
	mQP, err := lib.NewModel(highs.WithSolver("hipo"))
	if err != nil {
		t.Fatalf("NewModel(hipo QP): %v", err)
	}
	defer mQP.Close()

	u, _ := mQP.AddContinuousVar(0, 10, 0)
	v, _ := mQP.AddContinuousVar(0, 10, 0)
	_, _ = mQP.AddExprLE(highs.NewExpr().AddVar(u).AddVar(v), 5)
	qObj := highs.NewQuadExpr().
		AddSquaredLinExpr(-1, highs.NewExpr().AddVar(u).AddConst(-1.5)).
		AddSquaredLinExpr(-1, highs.NewExpr().AddVar(v).AddConst(-2.5)).
		AddConst(10)
	if err := mQP.SetQuadObjective(qObj, highs.Maximize); err != nil {
		t.Fatalf("SetQuadObjective: %v", err)
	}

	solQP, err := mQP.Solve(ctx)
	if err != nil || !solQP.IsOptimal() {
		t.Fatalf("HiPO QP Solve = (%+v, %v)", solQP, err)
	}
	assertNear(t, "HiPO QP obj", solQP.Objective, 10.0, 1e-4)
	assertNear(t, "HiPO QP u", solQP.Value(u), 1.5, 1e-4)
	assertNear(t, "HiPO QP v", solQP.Value(v), 2.5, 1e-4)
}

func buildMediumPDLPModel(t *testing.T, lib *highs.Library) *highs.Model {
	t.Helper()
	m, err := lib.NewModel(
		highs.WithSolver("hipdlp"),
		highs.WithPresolve("off"),
		highs.WithRandomSeed(1),
	)
	if err != nil {
		t.Fatalf("NewModel(hipdlp): %v", err)
	}

	// Deterministic medium-size LP (120 vars, 60 coupled constraints) that requires
	// many PDLP iterations so both callback and context interrupts fire reliably.
	const numVars = 120
	const numRows = 60
	vars := make([]highs.Var, numVars)
	for j := 0; j < numVars; j++ {
		cost := float64(1 + (j*7)%19)
		v, err := m.AddContinuousVar(0, 10, cost)
		if err != nil {
			t.Fatalf("AddContinuousVar(%d): %v", j, err)
		}
		vars[j] = v
	}
	for i := 0; i < numRows; i++ {
		expr := highs.NewExpr()
		for k := 0; k < 12; k++ {
			j := (i*7 + k*11) % numVars
			coeff := float64(1 + ((i+1)*(k+3))%13)
			expr.Add(coeff, vars[j])
		}
		if _, err := m.AddExprGE(expr, float64(40+(i*5)%30)); err != nil {
			t.Fatalf("AddExprGE(%d): %v", i, err)
		}
	}
	return m
}

func TestNativePDLPInterruptAndCancel(t *testing.T) {
	lib := loadNativeLibrary(t)

	t.Run("UserCallbackInterrupt", func(t *testing.T) {
		m := buildMediumPDLPModel(t, lib)
		defer m.Close()

		var fired bool
		var lastIter int
		if err := m.SetCallback(func(ev highs.CallbackEvent, act *highs.CallbackAction) {
			if ev.Type == highs.CallbackPdlpInterrupt {
				fired = true
				lastIter = ev.PDLPIterations
				if ev.PDLPIterations >= 1 {
					act.Interrupt()
				}
			}
		}, highs.CallbackPdlpInterrupt); err != nil {
			t.Fatalf("SetCallback(CallbackPdlpInterrupt): %v", err)
		}

		sol, err := m.Solve(context.Background())
		if err != nil {
			t.Fatalf("Solve(hipdlp callback interrupt): %v", err)
		}
		if !fired {
			t.Fatal("expected CallbackPdlpInterrupt to fire during HiPDLP solve")
		}
		if sol.Status != highs.ModelStatusInterrupt && sol.Status != highs.ModelStatusHighsInterrupt {
			t.Fatalf("Status = %v, want Interrupt (lastIter=%d)", sol.Status, lastIter)
		}
		t.Logf("HiPDLP interrupted via CallbackPdlpInterrupt at iter=%d status=%s", lastIter, sol.Status)
	})

	t.Run("ContextCancel", func(t *testing.T) {
		m := buildMediumPDLPModel(t, lib)
		defer m.Close()

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		// Trigger ctx cancellation inside the first PDLP callback (without calling
		// action.Interrupt), verifying our watcher goroutine + interruptCallbackTypes
		// interrupt HiPDLP automatically on subsequent iterations.
		var cancelOnce sync.Once
		if err := m.SetCallback(func(ev highs.CallbackEvent, _ *highs.CallbackAction) {
			if ev.Type == highs.CallbackPdlpInterrupt && ev.PDLPIterations >= 1 {
				cancelOnce.Do(cancel)
			}
		}, highs.CallbackPdlpInterrupt); err != nil {
			t.Fatalf("SetCallback: %v", err)
		}

		sol, err := m.Solve(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Solve(canceled ctx on hipdlp) err = %v (status=%v), want context.Canceled", err, sol.Status)
		}
		if sol.Status != highs.ModelStatusInterrupt && sol.Status != highs.ModelStatusHighsInterrupt {
			t.Fatalf("Status = %v, want Interrupt", sol.Status)
		}
	})
}

func TestNativeBasisFileIOInteroperability(t *testing.T) {
	lib := loadNativeLibrary(t)
	ctx := context.Background()

	buildNamedLP := func() (*highs.Model, highs.Var, highs.Var) {
		m, err := lib.NewModel(highs.WithPresolve("off"))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
		y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
		c0, _ := m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
		c1, _ := m.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})
		_ = m.SetVarName(x, "x_var")
		_ = m.SetVarName(y, "y_var")
		_ = m.SetConstraintName(c0, "c_sum")
		_ = m.SetConstraintName(c1, "c_weighted")
		return m, x, y
	}

	dir := t.TempDir()

	// 1. Go WriteBasis -> HiGHS native read_basis_file interoperability.
	m1, x1, y1 := buildNamedLP()
	defer m1.Close()
	sol1, err := m1.Solve(ctx)
	if err != nil || !sol1.IsOptimal() || !sol1.Info.BasisValid {
		t.Fatalf("m1 Solve = (%+v, %v)", sol1, err)
	}
	assertNear(t, "m1 obj", sol1.Objective, 10.0, 1e-6)
	_, _ = x1, y1

	goBasPath := filepath.Join(dir, "from_go.bas")
	if err := m1.WriteBasis(goBasPath); err != nil {
		t.Fatalf("m1.WriteBasis: %v", err)
	}

	m2, x2, y2 := buildNamedLP()
	defer m2.Close()
	if err := m2.SetOptionString("read_basis_file", goBasPath); err != nil {
		t.Fatalf("m2 SetOptionString(read_basis_file): %v", err)
	}
	sol2, err := m2.Solve(ctx)
	if err != nil || !sol2.IsOptimal() {
		t.Fatalf("m2 Solve with Go-written basis = (%+v, %v)", sol2, err)
	}
	assertNear(t, "m2 obj", sol2.Objective, 10.0, 1e-6)
	assertNear(t, "m2 x", sol2.Value(x2), 2.0, 1e-6)
	assertNear(t, "m2 y", sol2.Value(y2), 2.0, 1e-6)
	if sol2.Info.SimplexIterations != 0 {
		t.Fatalf("expected 0 simplex iterations warm-starting via HiGHS read_basis_file, got %d", sol2.Info.SimplexIterations)
	}

	// 2. HiGHS native write_basis_file -> Go ReadBasis interoperability.
	hiBasPath := filepath.Join(dir, "from_highs.bas")
	m3, _, _ := buildNamedLP()
	defer m3.Close()
	if err := m3.SetOptionString("write_basis_file", hiBasPath); err != nil {
		t.Fatalf("m3 SetOptionString(write_basis_file): %v", err)
	}
	if sol3, err := m3.Solve(ctx); err != nil || !sol3.IsOptimal() {
		t.Fatalf("m3 Solve(write_basis_file) = (%+v, %v)", sol3, err)
	}

	m4, x4, y4 := buildNamedLP()
	defer m4.Close()
	if err := m4.ReadBasis(hiBasPath); err != nil {
		t.Fatalf("m4.ReadBasis(HiGHS-written .bas): %v", err)
	}
	sol4, err := m4.Solve(ctx)
	if err != nil || !sol4.IsOptimal() {
		t.Fatalf("m4 Solve after Go ReadBasis = (%+v, %v)", sol4, err)
	}
	assertNear(t, "m4 obj", sol4.Objective, 10.0, 1e-6)
	assertNear(t, "m4 x", sol4.Value(x4), 2.0, 1e-6)
	assertNear(t, "m4 y", sol4.Value(y4), 2.0, 1e-6)
	if sol4.Info.SimplexIterations != 0 {
		t.Fatalf("expected 0 simplex iterations warm-starting via Go ReadBasis, got %d", sol4.Info.SimplexIterations)
	}
}

func TestNativeMIPSolutionPool(t *testing.T) {
	lib := loadNativeLibrary(t)
	ctx := context.Background()

	buildKnapsack := func(opts ...highs.ModelOption) (*highs.Model, []highs.Var) {
		baseOpts := append([]highs.ModelOption{highs.WithRandomSeed(7)}, opts...)
		m, err := lib.NewModel(baseOpts...)
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		const n = 20
		vars := make([]highs.Var, n)
		for i := 0; i < n; i++ {
			v, err := m.AddBinaryVar(float64(13 + (i*11)%23))
			if err != nil {
				t.Fatalf("AddBinaryVar(%d): %v", i, err)
			}
			vars[i] = v
		}
		_ = m.SetObjectiveSense(highs.Maximize)
		for k := 0; k < 4; k++ {
			e := highs.NewExpr()
			total := 0.0
			for i, v := range vars {
				w := float64(5 + ((i+2)*(k+3)*7)%29)
				e.Add(w, v)
				total += w
			}
			_, _ = m.AddExprLE(e, math.Floor(total*0.45))
		}
		return m, vars
	}

	// 1. Default improving-incumbent history (matches C++ getSavedMipSolutions).
	m1, vars1 := buildKnapsack(highs.WithSaveMIPSolutions(true))
	var userLogCount int
	_ = m1.SetOutputFlag(true)
	_ = m1.SetOptionBool("log_to_console", false)
	_ = m1.SetCallback(func(ev highs.CallbackEvent, _ *highs.CallbackAction) {
		if ev.Type != highs.CallbackLogging {
			t.Errorf("unexpected user callback type %v (only subscribed to CallbackLogging)", ev.Type)
		}
		userLogCount++
	}, highs.CallbackLogging)

	sol1, err := m1.Solve(ctx)
	if err != nil || !sol1.IsOptimal() {
		t.Fatalf("m1 Solve = (%+v, %v)", sol1, err)
	}
	saved1, err := m1.SavedMIPSolutions()
	if err != nil {
		t.Fatalf("SavedMIPSolutions: %v", err)
	}
	// Close model before reading snapshots to verify Go-owned lifetime.
	_ = m1.Close()

	if len(saved1) == 0 {
		t.Fatal("expected at least 1 saved improving MIP solution")
	}
	if userLogCount == 0 {
		t.Fatal("expected coexisting CallbackLogging user callback to fire")
	}
	t.Logf("MIPSolutionPoolImproving recorded %d incumbents (final obj=%.4f)", len(saved1), sol1.Objective)
	for i, s := range saved1 {
		if len(s.ColValues) != len(vars1) {
			t.Fatalf("saved1[%d].ColValues len = %d, want %d", i, len(s.ColValues), len(vars1))
		}
		if i > 0 && s.Objective < saved1[i-1].Objective-1e-6 {
			t.Fatalf("expected non-decreasing Maximize incumbent objectives: [%d]=%v < [%d]=%v", i, s.Objective, i-1, saved1[i-1].Objective)
		}
	}
	assertNear(t, "last saved incumbent obj", saved1[len(saved1)-1].Objective, sol1.Objective, 1e-5)

	// 2. Capped AllFeasible pool (maxSolutions=2).
	m2, vars2 := buildKnapsack(highs.WithMIPSolutionPool(highs.MIPSolutionPoolAllFeasible, 2))
	defer m2.Close()
	sol2, err := m2.Solve(ctx)
	if err != nil || !sol2.IsOptimal() {
		t.Fatalf("m2 Solve = (%+v, %v)", sol2, err)
	}
	saved2, err := m2.SavedMIPSolutions()
	if err != nil {
		t.Fatalf("m2 SavedMIPSolutions: %v", err)
	}
	if len(saved2) == 0 || len(saved2) > 2 {
		t.Fatalf("capped AllFeasible pool len = %d, want in [1, 2]", len(saved2))
	}
	if len(saved2[0].ColValues) != len(vars2) {
		t.Fatalf("saved2[0].ColValues len = %d, want %d", len(saved2[0].ColValues), len(vars2))
	}
}

func TestNativeStandardFormLP(t *testing.T) {
	lib := loadNativeLibrary(t)
	ctx := context.Background()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	verifyRoundTrip := func(t *testing.T, name string, m *highs.Model) {
		t.Helper()
		origLP, err := m.LP(highs.MatrixFormatRowwise)
		if err != nil {
			t.Fatalf("%s: LP(Rowwise): %v", name, err)
		}
		solOrig, err := m.Solve(ctx)
		if err != nil || !solOrig.IsOptimal() {
			t.Fatalf("%s: Solve original = (%+v, %v)", name, solOrig, err)
		}

		sf, err := m.StandardFormLP()
		if err != nil {
			t.Fatalf("%s: StandardFormLP: %v", name, err)
		}

		mSF, err := lib.NewModel()
		if err != nil {
			t.Fatalf("%s: NewModel sf: %v", name, err)
		}
		defer mSF.Close()
		_ = mSF.SetOutputFlag(false)
		if err := mSF.PassModel(sf.ToModelSpec()); err != nil {
			t.Fatalf("%s: PassModel(sf.ToModelSpec()): %v", name, err)
		}
		solSF, err := mSF.Solve(ctx)
		if err != nil || !solSF.IsOptimal() {
			t.Fatalf("%s: Solve standard form = (%+v, %v)", name, solSF, err)
		}

		gotObj := sf.OriginalObjective(solSF.Objective)
		relDiff := math.Abs(gotObj-solOrig.Objective) / math.Max(1.0, math.Abs(solOrig.Objective))
		if relDiff >= 1e-10 {
			t.Fatalf("%s: objective mismatch: orig=%v sf->orig=%v (relDiff=%g)", name, solOrig.Objective, gotObj, relDiff)
		}

		xOrig, err := sf.RecoverColValues(solSF.ColValues)
		if err != nil {
			t.Fatalf("%s: RecoverColValues: %v", name, err)
		}
		if len(xOrig) != len(origLP.ColCosts) {
			t.Fatalf("%s: recovered len = %d, want %d", name, len(xOrig), len(origLP.ColCosts))
		}
		for j, x := range xOrig {
			if x < origLP.ColLowers[j]-1e-7 || x > origLP.ColUppers[j]+1e-7 {
				t.Fatalf("%s: recovered x[%d]=%v violates bounds [%v, %v]", name, j, x, origLP.ColLowers[j], origLP.ColUppers[j])
			}
		}
		nnz := len(origLP.A.Values)
		for r := range origLP.RowLowers {
			act := 0.0
			if nnz > 0 {
				s := int(origLP.A.Starts[r])
				e := nnz
				if r+1 < len(origLP.RowLowers) {
					e = int(origLP.A.Starts[r+1])
				}
				for k := s; k < e; k++ {
					act += origLP.A.Values[k] * xOrig[origLP.A.Indices[k]]
				}
			}
			if act < origLP.RowLowers[r]-1e-7 || act > origLP.RowUppers[r]+1e-7 {
				t.Fatalf("%s: recovered row[%d] activity=%v violates [%v, %v]", name, r, act, origLP.RowLowers[r], origLP.RowUppers[r])
			}
		}
		recomputedObj := origLP.Offset
		for j, c := range origLP.ColCosts {
			recomputedObj += c * xOrig[j]
		}
		assertNear(t, name+" recovered objective", recomputedObj, solOrig.Objective, 1e-7)
	}

	// 1. Upstream TestLpSolvers.cpp TEST_CASE("standard-form-lp") (Minimize).
	baseSpec := highs.ModelSpec{
		Sense:     highs.Minimize,
		Offset:    -0.5,
		ColCosts:  []float64{1, 1, 1, -1},
		ColLowers: []float64{1, negInf, negInf, -1},
		ColUppers: []float64{posInf, posInf, 2, 3},
		RowLowers: []float64{0, 1, negInf},
		RowUppers: []float64{4, posInf, 4},
		A: highs.SparseMatrix{
			Format:  highs.MatrixFormatColwise,
			Starts:  []int32{0, 2, 4, 6},
			Indices: []int32{0, 2, 0, 1, 1, 2, 0, 2},
			Values:  []float64{1, 1, 1, 1, 1, 1, 1, 1},
		},
	}

	m1, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel m1: %v", err)
	}
	defer m1.Close()
	_ = m1.SetOutputFlag(false)
	if err := m1.PassModel(baseSpec); err != nil {
		t.Fatalf("PassModel baseSpec: %v", err)
	}
	verifyRoundTrip(t, "upstream-min", m1)

	// 2. Add fixed column, fixed equality row, free row, and switch to Maximize.
	m2, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel m2: %v", err)
	}
	defer m2.Close()
	_ = m2.SetOutputFlag(false)
	if err := m2.PassModel(baseSpec); err != nil {
		t.Fatalf("PassModel m2: %v", err)
	}
	fixedVar, err := m2.AddVar(1.0, 1.0, -2.0)
	if err != nil {
		t.Fatalf("AddVar fixed col: %v", err)
	}
	for _, entry := range []struct {
		row highs.Constraint
		val float64
	}{{0, -1}, {1, 1}, {2, -1}} {
		if err := m2.SetCoeff(entry.row, fixedVar, entry.val); err != nil {
			t.Fatalf("SetCoeff(%d, fixedVar): %v", entry.row, err)
		}
	}
	if _, err := m2.AddEQ(1.0,
		highs.Term{Var: 0, Coeff: -2},
		highs.Term{Var: 1, Coeff: -1},
		highs.Term{Var: 2, Coeff: 1},
		highs.Term{Var: 3, Coeff: 3},
	); err != nil {
		t.Fatalf("AddEQ fixed row: %v", err)
	}
	if _, err := m2.AddConstraint(negInf, posInf,
		highs.Term{Var: 0, Coeff: 2},
		highs.Term{Var: 1, Coeff: -3},
	); err != nil {
		t.Fatalf("AddConstraint free row: %v", err)
	}
	if err := m2.SetObjectiveSense(highs.Maximize); err != nil {
		t.Fatalf("SetObjectiveSense(Maximize): %v", err)
	}
	verifyRoundTrip(t, "upstream-max-fixed-free", m2)

	// 3. PresolvedLP -> ModelSpec.StandardFormLP round-trip on a model that stays non-empty after presolve.
	m3, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel m3: %v", err)
	}
	defer m3.Close()
	_ = m3.SetOutputFlag(false)
	m3Vars := make([]highs.Var, 4)
	costs := []float64{-3, -5, -4, -2}
	for i := range m3Vars {
		v, err := m3.AddContinuousVar(0, 10, costs[i])
		if err != nil {
			t.Fatalf("AddContinuousVar m3[%d]: %v", i, err)
		}
		m3Vars[i] = v
	}
	_, _ = m3.AddLE(12, highs.Term{Var: m3Vars[0], Coeff: 2}, highs.Term{Var: m3Vars[1], Coeff: 1}, highs.Term{Var: m3Vars[2], Coeff: 3}, highs.Term{Var: m3Vars[3], Coeff: 1})
	_, _ = m3.AddLE(10, highs.Term{Var: m3Vars[0], Coeff: 1}, highs.Term{Var: m3Vars[1], Coeff: 3}, highs.Term{Var: m3Vars[2], Coeff: 1}, highs.Term{Var: m3Vars[3], Coeff: 2})
	_, _ = m3.AddGE(3, highs.Term{Var: m3Vars[0], Coeff: 1}, highs.Term{Var: m3Vars[1], Coeff: 1}, highs.Term{Var: m3Vars[2], Coeff: 2}, highs.Term{Var: m3Vars[3], Coeff: 1})
	if err := m3.Presolve(); err != nil {
		t.Fatalf("m3.Presolve: %v", err)
	}
	presolved, err := m3.PresolvedLP(highs.MatrixFormatColwise)
	if err != nil {
		t.Fatalf("PresolvedLP: %v", err)
	}
	if len(presolved.ColCosts) == 0 || len(presolved.RowLowers) == 0 {
		t.Fatalf("expected non-empty presolved LP, got %d cols x %d rows", len(presolved.ColCosts), len(presolved.RowLowers))
	}
	sfPresolved, err := presolved.StandardFormLP()
	if err != nil {
		t.Fatalf("presolved.StandardFormLP: %v", err)
	}
	mPresolvedSF, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel presolved sf: %v", err)
	}
	defer mPresolvedSF.Close()
	_ = mPresolvedSF.SetOutputFlag(false)
	if err := mPresolvedSF.PassModel(sfPresolved.ToModelSpec()); err != nil {
		t.Fatalf("PassModel presolved sf: %v", err)
	}
	solPresolvedSF, err := mPresolvedSF.Solve(ctx)
	if err != nil || !solPresolvedSF.IsOptimal() {
		t.Fatalf("Solve presolved sf = (%+v, %v)", solPresolvedSF, err)
	}
	solM3, err := m3.Solve(ctx)
	if err != nil || !solM3.IsOptimal() {
		t.Fatalf("Solve m3 = (%+v, %v)", solM3, err)
	}
	assertNear(t, "presolved standard-form objective", sfPresolved.OriginalObjective(solPresolvedSF.Objective), solM3.Objective, 1e-7)

	// 4. Empty model (mirrors upstream TEST_CASE("standard-form-empty-lp")).
	mEmpty, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel empty: %v", err)
	}
	defer mEmpty.Close()
	sfEmpty, err := mEmpty.StandardFormLP()
	if err != nil {
		t.Fatalf("empty StandardFormLP: %v", err)
	}
	if sfEmpty.NumCol != 0 || sfEmpty.NumRow != 0 || sfEmpty.NumNz() != 0 {
		t.Fatalf("empty StandardFormLP dims = (%d, %d, %d), want (0, 0, 0)", sfEmpty.NumCol, sfEmpty.NumRow, sfEmpty.NumNz())
	}
}
