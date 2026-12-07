package highs

import (
	"errors"
	"math"
	"slices"
	"testing"
	"unsafe"

	"github.com/bububa/highsgo/internal/abi"
)

func TestStandardFormLPUpstreamParityAndRowwiseEquivalence(t *testing.T) {
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	// Mirrors ERGO-Code/HiGHS check/TestLpSolvers.cpp TEST_CASE("standard-form-lp").
	colSpec := &ModelSpec{
		Sense:     Minimize,
		Offset:    -0.5,
		ColCosts:  []float64{1, 1, 1, -1},
		ColLowers: []float64{1, negInf, negInf, -1},
		ColUppers: []float64{posInf, posInf, 2, 3},
		RowLowers: []float64{0, 1, negInf},
		RowUppers: []float64{4, posInf, 4},
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  []int32{0, 2, 4, 6},
			Indices: []int32{0, 2, 0, 1, 1, 2, 0, 2},
			Values:  []float64{1, 1, 1, 1, 1, 1, 1, 1},
		},
	}

	sf, err := colSpec.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP(Colwise): %v", err)
	}

	if sf.OriginalSense != Minimize || sf.OrigNumCol != 4 || sf.OrigNumRow != 3 {
		t.Fatalf("unexpected orig metadata: sense=%v cols=%d rows=%d", sf.OriginalSense, sf.OrigNumCol, sf.OrigNumRow)
	}
	if sf.NumCol != 10 || sf.NumRow != 5 || sf.NumNz() != 20 {
		t.Fatalf("dimensions = (%d cols, %d rows, %d nnz), want (10, 5, 20)", sf.NumCol, sf.NumRow, sf.NumNz())
	}
	if sf.Offset != 3.5 {
		t.Fatalf("Offset = %v, want 3.5", sf.Offset)
	}

	wantCost := []float64{1, 1, -1, -1, 0, -1, 0, 0, 0, 0}
	wantRHS := []float64{0, 4, -1, 2, 4}
	wantStarts := []int32{0, 3, 6, 8, 12, 13, 16, 17, 18, 19}
	wantIndices := []int32{
		0, 1, 3, // col 0
		0, 1, 2, // col 1 (x1+)
		2, 3, // col 2 (shifted upper)
		0, 1, 3, 4, // col 3 (boxed, includes ubRow 4)
		4,       // col 4 (boxed slack for col 3)
		0, 1, 2, // col 5 (x1-)
		0, // col 6 (row 0 lower surplus)
		1, // col 7 (row 0 upper slack)
		2, // col 8 (row 1 lower surplus)
		3, // col 9 (row 2 upper slack)
	}
	wantValues := []float64{
		1, 1, 1,
		1, 1, 1,
		-1, -1,
		1, 1, 1, 1,
		1,
		-1, -1, -1,
		-1,
		1,
		-1,
		1,
	}

	if !slices.Equal(sf.Cost, wantCost) {
		t.Fatalf("Cost = %v, want %v", sf.Cost, wantCost)
	}
	if !slices.Equal(sf.RHS, wantRHS) {
		t.Fatalf("RHS = %v, want %v", sf.RHS, wantRHS)
	}
	if sf.A.Format != MatrixFormatColwise {
		t.Fatalf("A.Format = %v, want Colwise", sf.A.Format)
	}
	if !slices.Equal(sf.A.Starts, wantStarts) {
		t.Fatalf("A.Starts = %v, want %v", sf.A.Starts, wantStarts)
	}
	if !slices.Equal(sf.A.Indices, wantIndices) {
		t.Fatalf("A.Indices = %v, want %v", sf.A.Indices, wantIndices)
	}
	if !slices.Equal(sf.A.Values, wantValues) {
		t.Fatalf("A.Values = %v, want %v", sf.A.Values, wantValues)
	}

	// Same LP in row-wise (CSR) format must produce bit-for-bit identical CSC StandardFormLP.
	rowSpec := &ModelSpec{
		Sense:     colSpec.Sense,
		Offset:    colSpec.Offset,
		ColCosts:  colSpec.ColCosts,
		ColLowers: colSpec.ColLowers,
		ColUppers: colSpec.ColUppers,
		RowLowers: colSpec.RowLowers,
		RowUppers: colSpec.RowUppers,
		A: SparseMatrix{
			Format:  MatrixFormatRowwise,
			Starts:  []int32{0, 3, 5},
			Indices: []int32{0, 1, 3, 1, 2, 0, 2, 3},
			Values:  []float64{1, 1, 1, 1, 1, 1, 1, 1},
		},
	}
	sfRow, err := rowSpec.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP(Rowwise): %v", err)
	}
	if sfRow.Offset != sf.Offset ||
		!slices.Equal(sfRow.Cost, sf.Cost) ||
		!slices.Equal(sfRow.RHS, sf.RHS) ||
		!slices.Equal(sfRow.A.Starts, sf.A.Starts) ||
		!slices.Equal(sfRow.A.Indices, sf.A.Indices) ||
		!slices.Equal(sfRow.A.Values, sf.A.Values) {
		t.Fatalf("Rowwise conversion diverged from Colwise:\n  row=%+v\n  col=%+v", sfRow, sf)
	}

	// Check algebraic consistency via a known feasible standard-form point:
	// Choose x = (1, -1, 2, 3):
	//   x_sf[0]=0, x_sf[1]=0, x_sf[2]=0, x_sf[3]=4, x_sf[4]=0, x_sf[5]=1
	//   row 0 activity = 1 + (-1) + 3 = 3 -> s_lo=3 (col 6), s_hi=1 (col 7)
	//   row 1 activity = -1 + 2 = 1       -> s_lo=0 (col 8)
	//   row 2 activity = 1 + 2 + 3 = 6? Wait pick x = (1, -1, 0, 1):
	//   x_sf[0]=0, x_sf[1]=0, x_sf[2]=2, x_sf[3]=2, x_sf[4]=2, x_sf[5]=1
	//   row 0 = 1 - 1 + 1 = 1 -> col6=1, col7=3
	//   row 1 = -1 + 0 = -1 (infeasible). Pick x = (1, 1, 0, 1):
	//   x_sf = [0, 1, 2, 2, 2, 0, 3, 1, 0, 2]
	xSF := []float64{0, 1, 2, 2, 2, 0, 3, 1, 0, 2}
	ax := matVecCSC(sf.NumRow, sf.NumCol, sf.A, xSF)
	for i := range ax {
		if math.Abs(ax[i]-sf.RHS[i]) > 1e-12 {
			t.Fatalf("A*x_sf[%d] = %v, want RHS %v", i, ax[i], sf.RHS[i])
		}
	}
	origX, err := sf.RecoverColValues(xSF)
	if err != nil {
		t.Fatalf("RecoverColValues: %v", err)
	}
	wantOrigX := []float64{1, 1, 0, 1}
	if !slices.Equal(origX, wantOrigX) {
		t.Fatalf("RecoverColValues = %v, want %v", origX, wantOrigX)
	}
	sfObj := sf.Offset + dot(sf.Cost, xSF)
	origObj := colSpec.Offset + dot(colSpec.ColCosts, origX)
	if math.Abs(sf.OriginalObjective(sfObj)-origObj) > 1e-12 {
		t.Fatalf("OriginalObjective(%v) = %v, want %v", sfObj, sf.OriginalObjective(sfObj), origObj)
	}
}

func TestStandardFormLPMaximizeFixedAndFreeRow(t *testing.T) {
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	// Maximize 10 + 2*x0 - 3*x1 + 4*x2
	//   x0 in [2, 2] (fixed), x1 in (-Inf, 0] (upper=0), x2 in (-Inf, +Inf) (free)
	//   row 0: -Inf <= x0 + x1 + x2 <= +Inf (free row -> omitted)
	//   row 1: x0 - x1 + 2*x2 == 5 (equality row -> no slack)
	spec := &ModelSpec{
		Sense:     Maximize,
		Offset:    10,
		ColCosts:  []float64{2, -3, 4},
		ColLowers: []float64{2, negInf, negInf},
		ColUppers: []float64{2, 0, posInf},
		RowLowers: []float64{negInf, 5},
		RowUppers: []float64{posInf, 5},
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  []int32{0, 2, 4},
			Indices: []int32{0, 1, 0, 1, 0, 1},
			Values:  []float64{1, 1, 1, -1, 1, 2},
		},
	}

	sf, err := spec.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP: %v", err)
	}
	// Columns: x0(shifted), x1(negated), x2+, s_x0(fixed ub slack), x2- => 5 cols
	// Rows: eq row 1, x0 ub row => 2 rows
	if sf.NumCol != 5 || sf.NumRow != 2 {
		t.Fatalf("dimensions = (%d, %d), want (5, 2)", sf.NumCol, sf.NumRow)
	}
	// Sense=-1: offset = -10 + (-2)*2 = -14
	if sf.Offset != -14 {
		t.Fatalf("Offset = %v, want -14", sf.Offset)
	}
	// Costs: c0=-2, c1=-(-(-3))=-3, c2+=-4, s_x0=0, c2-=+4
	wantCost := []float64{-2, -3, -4, 0, 4}
	if !slices.Equal(sf.Cost, wantCost) {
		t.Fatalf("Cost = %v, want %v", sf.Cost, wantCost)
	}
	// RHS: row 0 (orig row 1): 5 - 1*2 = 3; row 1 (x0 ub): 2 - 1*2 = 0
	wantRHS := []float64{3, 0}
	if !slices.Equal(sf.RHS, wantRHS) {
		t.Fatalf("RHS = %v, want %v", sf.RHS, wantRHS)
	}

	// Pick feasible x = (2, -1, 1) -> row1 = 2 - (-1) + 2*1 = 5
	// x_sf = [0 (x0-2), 1 (0-x1), 1 (x2+), 0 (s_x0), 0 (x2-)]
	xSF := []float64{0, 1, 1, 0, 0}
	ax := matVecCSC(sf.NumRow, sf.NumCol, sf.A, xSF)
	for i := range ax {
		if math.Abs(ax[i]-sf.RHS[i]) > 1e-12 {
			t.Fatalf("A*x_sf[%d] = %v, want %v", i, ax[i], sf.RHS[i])
		}
	}
	origX, err := sf.RecoverColValues(xSF)
	if err != nil {
		t.Fatalf("RecoverColValues: %v", err)
	}
	if !slices.Equal(origX, []float64{2, -1, 1}) {
		t.Fatalf("RecoverColValues = %v, want [2 -1 1]", origX)
	}
	sfObj := sf.Offset + dot(sf.Cost, xSF)
	origObj := spec.Offset + dot(spec.ColCosts, origX) // 10 + 4 + 3 + 4 = 21
	if math.Abs(sf.OriginalObjective(sfObj)-origObj) > 1e-12 {
		t.Fatalf("OriginalObjective(%v) = %v, want %v", sfObj, sf.OriginalObjective(sfObj), origObj)
	}
}

func TestStandardFormLPEmptyDegenerateAndToModelSpecIsolation(t *testing.T) {
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	// 1. Empty 0x0 LP.
	empty := &ModelSpec{Sense: Minimize}
	sfEmpty, err := empty.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP(empty): %v", err)
	}
	if sfEmpty.NumCol != 0 || sfEmpty.NumRow != 0 || sfEmpty.NumNz() != 0 {
		t.Fatalf("empty dims = (%d, %d, %d), want (0, 0, 0)", sfEmpty.NumCol, sfEmpty.NumRow, sfEmpty.NumNz())
	}
	origEmpty, err := sfEmpty.RecoverColValues(nil)
	if err != nil || len(origEmpty) != 0 {
		t.Fatalf("RecoverColValues(empty) = (%v, %v)", origEmpty, err)
	}

	// 2. Zero-row LP with boxed + free variables and explicit zero-entry stripping.
	zeroRow := &ModelSpec{
		Sense:     Minimize,
		Offset:    1,
		ColCosts:  []float64{3, 5},
		ColLowers: []float64{1, negInf},
		ColUppers: []float64{4, posInf},
	}
	sfZR, err := zeroRow.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP(zeroRow): %v", err)
	}
	// Cols: x0, x1+, s_x0, x1- => 4 cols; Rows: 1 (x0+s_x0 = 3); Nnz: 2
	if sfZR.NumCol != 4 || sfZR.NumRow != 1 || sfZR.NumNz() != 2 || sfZR.Offset != 4 {
		t.Fatalf("zeroRow sf = %+v", sfZR)
	}

	// 3. Explicit 0.0 matrix entries are skipped cleanly in both Colwise and Rowwise.
	withZeros := &ModelSpec{
		Sense:     Minimize,
		ColCosts:  []float64{1},
		ColLowers: []float64{0},
		ColUppers: []float64{posInf},
		RowLowers: []float64{1},
		RowUppers: []float64{1},
		A: SparseMatrix{
			Format:  MatrixFormatRowwise,
			Starts:  []int32{0},
			Indices: []int32{0},
			Values:  []float64{0},
		},
	}
	sfZ, err := withZeros.StandardFormLP()
	if err != nil {
		t.Fatalf("StandardFormLP(withZeros): %v", err)
	}
	if sfZ.NumNz() != 0 {
		t.Fatalf("expected explicit 0.0 skipped, got NumNz=%d", sfZ.NumNz())
	}

	// 4. ToModelSpec deep-copy isolation.
	ms := sfZR.ToModelSpec()
	if ms.Sense != Minimize || len(ms.ColLowers) != sfZR.NumCol || len(ms.ColUppers) != sfZR.NumCol {
		t.Fatalf("unexpected ToModelSpec: %+v", ms)
	}
	ms.ColCosts[0] = 999
	ms.RowLowers[0] = 999
	ms.A.Values[0] = 999
	if sfZR.Cost[0] == 999 || sfZR.RHS[0] == 999 || sfZR.A.Values[0] == 999 {
		t.Fatal("mutating ToModelSpec mutated underlying StandardFormLP")
	}
}

func TestStandardFormLPValidationErrors(t *testing.T) {
	posInf := math.Inf(1)
	negInf := math.Inf(-1)
	nan := math.NaN()

	var nilSpec *ModelSpec
	if _, err := nilSpec.StandardFormLP(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil ModelSpec err = %v, want ErrInvalidInput", err)
	}

	cases := []struct {
		name string
		spec ModelSpec
	}{
		{
			name: "unknown sense",
			spec: ModelSpec{Sense: SenseUnknown},
		},
		{
			name: "NaN offset",
			spec: ModelSpec{Sense: Minimize, Offset: nan},
		},
		{
			name: "mismatched col bounds",
			spec: ModelSpec{Sense: Minimize, ColCosts: []float64{1}, ColLowers: []float64{0}},
		},
		{
			name: "mismatched row bounds",
			spec: ModelSpec{Sense: Minimize, RowLowers: []float64{0}},
		},
		{
			name: "Inf cost",
			spec: ModelSpec{Sense: Minimize, ColCosts: []float64{posInf}, ColLowers: []float64{0}, ColUppers: []float64{1}},
		},
		{
			name: "+Inf col lower",
			spec: ModelSpec{Sense: Minimize, ColCosts: []float64{1}, ColLowers: []float64{posInf}, ColUppers: []float64{posInf}},
		},
		{
			name: "-Inf row upper",
			spec: ModelSpec{Sense: Minimize, RowLowers: []float64{negInf}, RowUppers: []float64{negInf}},
		},
		{
			name: "NaN row lower",
			spec: ModelSpec{Sense: Minimize, RowLowers: []float64{nan}, RowUppers: []float64{1}},
		},
		{
			name: "invalid matrix format",
			spec: ModelSpec{Sense: Minimize, A: SparseMatrix{Format: MatrixFormat(99)}},
		},
		{
			name: "mismatched A indices and values",
			spec: ModelSpec{Sense: Minimize, A: SparseMatrix{Indices: []int32{0}, Values: []float64{1, 2}}},
		},
		{
			name: "bad A starts length",
			spec: ModelSpec{
				Sense: Minimize, ColCosts: []float64{1}, ColLowers: []float64{0}, ColUppers: []float64{1},
				RowLowers: []float64{0}, RowUppers: []float64{1},
				A: SparseMatrix{Format: MatrixFormatColwise, Starts: []int32{}, Indices: []int32{0}, Values: []float64{1}},
			},
		},
		{
			name: "overflowing offset during shift",
			spec: ModelSpec{
				Sense: Minimize, ColCosts: []float64{1e308}, ColLowers: []float64{1e10}, ColUppers: []float64{posInf},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.spec.StandardFormLP(); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("%s: err = %v, want ErrInvalidInput", tc.name, err)
			}
		})
	}

	var nilSF *StandardFormLP
	if nilSF.NumNz() != 0 || nilSF.OriginalObjective(5) != 5 {
		t.Fatal("nil StandardFormLP helper invariants failed")
	}
	if _, err := nilSF.RecoverColValues(nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil RecoverColValues err = %v, want ErrInvalidInput", err)
	}
	if ms := nilSF.ToModelSpec(); ms.Sense != Minimize || ms.A.Format != MatrixFormatColwise {
		t.Fatalf("nil ToModelSpec = %+v", ms)
	}

	uninit := &StandardFormLP{OrigNumCol: 1, NumCol: 1}
	if _, err := uninit.RecoverColValues([]float64{1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("uninit colMaps err = %v, want ErrInvalidInput", err)
	}

	validSF, err := (&ModelSpec{
		Sense:     Minimize,
		ColCosts:  []float64{1},
		ColLowers: []float64{0},
		ColUppers: []float64{posInf},
	}).StandardFormLP()
	if err != nil {
		t.Fatalf("validSF: %v", err)
	}
	if _, err := validSF.RecoverColValues([]float64{1, 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("wrong length RecoverColValues err = %v, want ErrInvalidInput", err)
	}
	if _, err := validSF.RecoverColValues([]float64{nan}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN RecoverColValues err = %v, want ErrInvalidInput", err)
	}
}

func TestModelMockStandardFormLP(t *testing.T) {
	const fakeInf = 1e200
	getLpErr := false

	api := &abi.API{
		Create:      func() uintptr { return 1 },
		Destroy:     func(uintptr) {},
		GetInfinity: func(uintptr) float64 { return fakeInf },
		GetNumCol:   func(uintptr) abi.HighsInt { return 2 },
		GetNumRow:   func(uintptr) abi.HighsInt { return 1 },
		GetNumNz:    func(uintptr) abi.HighsInt { return 2 },
		GetLp: func(h uintptr, aFmt abi.HighsInt, nc, nr, nnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64, integ *abi.HighsInt) abi.HighsInt {
			if getLpErr {
				return abi.StatusError
			}
			if aFmt != abi.MatrixFormatColwise {
				t.Errorf("expected Colwise GetLp request, got %d", aFmt)
			}
			*nc = 2
			*nr = 1
			*nnz = 2
			*sense = abi.ObjSenseMinimize
			*off = 2.0
			copy(unsafe.Slice(cc, 2), []float64{3, 4})
			// Use finite fakeInf bounds to verify m.inf threshold handling.
			copy(unsafe.Slice(cl, 2), []float64{1, -fakeInf})
			copy(unsafe.Slice(cu, 2), []float64{fakeInf, 5})
			copy(unsafe.Slice(rl, 1), []float64{-fakeInf})
			copy(unsafe.Slice(ru, 1), []float64{10})
			copy(unsafe.Slice(as, 2), []abi.HighsInt{0, 1})
			copy(unsafe.Slice(ai, 2), []abi.HighsInt{0, 0})
			copy(unsafe.Slice(av, 2), []float64{1, 2})
			return abi.StatusOK
		},
	}

	m := &Model{api: api, handle: 1, inf: fakeInf}
	sf, err := m.StandardFormLP()
	if err != nil {
		t.Fatalf("m.StandardFormLP: %v", err)
	}
	// x0 >= 1 (lower shift +1), x1 <= 5 (upper shift 5-X1), row0 <= 10 (+slack)
	// Offset = 2 + 3*1 + 4*5 = 25; RHS[0] = 10 - 1*1 - 2*5 = -1
	if sf.NumCol != 3 || sf.NumRow != 1 || sf.Offset != 25 || sf.RHS[0] != -1 {
		t.Fatalf("unexpected mock sf: %+v", sf)
	}

	getLpErr = true
	if _, err := m.StandardFormLP(); !errors.Is(err, ErrNativeCall) {
		t.Fatalf("GetLp failure err = %v, want ErrNativeCall", err)
	}

	_ = m.Close()
	if _, err := m.StandardFormLP(); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed StandardFormLP err = %v, want ErrClosed", err)
	}
}

func matVecCSC(numRow, numCol int, a SparseMatrix, x []float64) []float64 {
	y := make([]float64, numRow)
	nnz := len(a.Values)
	for j := 0; j < numCol; j++ {
		if nnz == 0 {
			break
		}
		s := int(a.Starts[j])
		e := nnz
		if j+1 < numCol {
			e = int(a.Starts[j+1])
		}
		for k := s; k < e; k++ {
			y[a.Indices[k]] += a.Values[k] * x[j]
		}
	}
	return y
}

func dot(a, b []float64) float64 {
	sum := 0.0
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}
