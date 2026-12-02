package highs

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/bububa/highsgo/internal/abi"
)

type fakeRow struct {
	lower, upper float64
	indices      []abi.HighsInt
	values       []float64
}

type fakeCol struct {
	cost, lower, upper float64
	varType            abi.HighsInt
}

type fakeModelState struct {
	mu           sync.Mutex
	destroyed    bool
	destroyCount int
	sense        abi.HighsInt
	offset       float64
	cols         []fakeCol
	rows         []fakeRow
	boolOpts     map[string]abi.HighsInt
	intOpts      map[string]abi.HighsInt
	doubleOpts   map[string]float64
	strOpts      map[string]string
	timeLimitLog []float64
	runCount     int
	zeroClocks   int
	callbackPtr  uintptr
	callbackData uintptr
	startedCBs   map[abi.HighsInt]bool
	stoppedCBs   map[abi.HighsInt]bool

	runRC         abi.HighsInt
	modelStatus   abi.HighsInt
	objective     float64
	getSolutionRC abi.HighsInt
	primalStatus  abi.HighsInt
	dualStatus    abi.HighsInt
	colValues     []float64
	colDuals      []float64
	rowValues     []float64
	rowDuals      []float64
	onRun         func(st *fakeModelState)
}

type fakeBackend struct {
	mu     sync.Mutex
	nextID uintptr
	models map[uintptr]*fakeModelState
	verBuf []byte
	api    *abi.API
}

func newFakeBackend() *fakeBackend {
	b := &fakeBackend{
		models: make(map[uintptr]*fakeModelState),
		verBuf: append([]byte(abi.PinnedVersion), 0),
	}
	get := func(h uintptr) *fakeModelState {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.models[h]
	}

	b.api = &abi.API{
		Version:      func() *byte { return &b.verBuf[0] },
		VersionMajor: func() abi.HighsInt { return abi.PinnedMajor },
		VersionMinor: func() abi.HighsInt { return abi.PinnedMinor },
		VersionPatch: func() abi.HighsInt { return abi.PinnedPatch },
		GetSizeofHighsInt: func(uintptr) abi.HighsInt {
			return abi.ExpectedSizeofHighsInt
		},
		GetInfinity: func(uintptr) float64 { return math.Inf(1) },
		Create: func() uintptr {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.nextID++
			id := b.nextID
			b.models[id] = &fakeModelState{
				sense:        abi.ObjSenseMinimize,
				boolOpts:     make(map[string]abi.HighsInt),
				intOpts:      make(map[string]abi.HighsInt),
				doubleOpts:   map[string]float64{"time_limit": math.Inf(1)},
				strOpts:      make(map[string]string),
				startedCBs:   make(map[abi.HighsInt]bool),
				stoppedCBs:   make(map[abi.HighsInt]bool),
				runRC:        abi.StatusOK,
				modelStatus:  abi.ModelStatusOptimal,
				primalStatus: abi.SolutionStatusFeasible,
				dualStatus:   abi.SolutionStatusFeasible,
			}
			return id
		},
		Destroy: func(h uintptr) {
			st := get(h)
			if st == nil {
				return
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			st.destroyed = true
			st.destroyCount++
		},
		Clear: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols = nil
			st.rows = nil
			return abi.StatusOK
		},
		ClearModel: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols = nil
			st.rows = nil
			return abi.StatusOK
		},
		ClearSolver: func(h uintptr) abi.HighsInt {
			return abi.StatusOK
		},
		AddCol: func(h uintptr, cost, lower, upper float64, numNewNz abi.HighsInt, index *abi.HighsInt, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols = append(st.cols, fakeCol{cost: cost, lower: lower, upper: upper})
			return abi.StatusOK
		},
		AddCols: func(h uintptr, numNewCol abi.HighsInt, costs, lower, upper *float64, numNewNz abi.HighsInt, starts, index *abi.HighsInt, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			n := int(numNewCol)
			cSlice := unsafe.Slice(costs, n)
			lSlice := unsafe.Slice(lower, n)
			uSlice := unsafe.Slice(upper, n)
			for i := 0; i < n; i++ {
				st.cols = append(st.cols, fakeCol{cost: cSlice[i], lower: lSlice[i], upper: uSlice[i]})
			}
			return abi.StatusOK
		},
		AddRow: func(h uintptr, lower, upper float64, numNewNz abi.HighsInt, index *abi.HighsInt, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			row := fakeRow{lower: lower, upper: upper}
			if numNewNz > 0 {
				row.indices = append([]abi.HighsInt(nil), unsafe.Slice(index, int(numNewNz))...)
				row.values = append([]float64(nil), unsafe.Slice(value, int(numNewNz))...)
			}
			st.rows = append(st.rows, row)
			return abi.StatusOK
		},
		AddRows: func(uintptr, abi.HighsInt, *float64, *float64, abi.HighsInt, *abi.HighsInt, *abi.HighsInt, *float64) abi.HighsInt {
			return abi.StatusOK
		},
		PassModel: func(h uintptr, numCol, numRow, numNz, qNumNz, aFormat, qFormat, sense abi.HighsInt, offset float64,
			colCost, colLower, colUpper, rowLower, rowUpper *float64,
			aStart, aIndex *abi.HighsInt, aValue *float64,
			qStart, qIndex *abi.HighsInt, qValue *float64,
			integrality *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.sense = sense
			st.offset = offset
			st.cols = make([]fakeCol, int(numCol))
			st.rows = make([]fakeRow, int(numRow))
			return abi.StatusOK
		},
		PassHessian: func(uintptr, abi.HighsInt, abi.HighsInt, abi.HighsInt, *abi.HighsInt, *abi.HighsInt, *float64) abi.HighsInt {
			return abi.StatusOK
		},
		ChangeObjectiveSense: func(h uintptr, sense abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.sense = sense
			return abi.StatusOK
		},
		ChangeObjectiveOffset: func(h uintptr, offset float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.offset = offset
			return abi.StatusOK
		},
		ChangeColIntegrality: func(h uintptr, col, integrality abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols[col].varType = integrality
			return abi.StatusOK
		},
		ChangeColCost: func(h uintptr, col abi.HighsInt, cost float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols[col].cost = cost
			return abi.StatusOK
		},
		ChangeColBounds: func(h uintptr, col abi.HighsInt, lower, upper float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols[col].lower = lower
			st.cols[col].upper = upper
			return abi.StatusOK
		},
		ChangeRowBounds: func(h uintptr, row abi.HighsInt, lower, upper float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.rows[row].lower = lower
			st.rows[row].upper = upper
			return abi.StatusOK
		},
		ChangeCoeff: func(uintptr, abi.HighsInt, abi.HighsInt, float64) abi.HighsInt {
			return abi.StatusOK
		},
		GetNumCol: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			return abi.HighsInt(len(st.cols))
		},
		GetNumRow: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			return abi.HighsInt(len(st.rows))
		},
		GetNumNz: func(uintptr) abi.HighsInt { return 0 },
		SetBoolOptionValue: func(h uintptr, option *byte, value abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.boolOpts[abi.GoString(option)] = value
			return abi.StatusOK
		},
		SetIntOptionValue: func(h uintptr, option *byte, value abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.intOpts[abi.GoString(option)] = value
			return abi.StatusOK
		},
		SetDoubleOptionValue: func(h uintptr, option *byte, value float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			name := abi.GoString(option)
			st.doubleOpts[name] = value
			if name == "time_limit" {
				st.timeLimitLog = append(st.timeLimitLog, value)
			}
			return abi.StatusOK
		},
		SetStringOptionValue: func(h uintptr, option *byte, value *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.strOpts[abi.GoString(option)] = abi.GoString(value)
			return abi.StatusOK
		},
		GetBoolOptionValue: func(h uintptr, option *byte, value *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.boolOpts[abi.GoString(option)]
			if !ok {
				return abi.StatusError
			}
			*value = v
			return abi.StatusOK
		},
		GetIntOptionValue: func(h uintptr, option *byte, value *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.intOpts[abi.GoString(option)]
			if !ok {
				return abi.StatusError
			}
			*value = v
			return abi.StatusOK
		},
		GetDoubleOptionValue: func(h uintptr, option *byte, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.doubleOpts[abi.GoString(option)]
			if !ok {
				return abi.StatusError
			}
			*value = v
			return abi.StatusOK
		},
		GetStringOptionValue: func(h uintptr, option *byte, value *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.strOpts[abi.GoString(option)]
			if !ok {
				return abi.StatusError
			}
			dst := unsafe.Slice(value, abi.MaxStringLength)
			n := copy(dst[:abi.MaxStringLength-1], v)
			dst[n] = 0
			return abi.StatusOK
		},
		ZeroAllClocks: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.zeroClocks++
			return abi.StatusOK
		},
		Run: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			st.runCount++
			cb := st.onRun
			rc := st.runRC
			st.mu.Unlock()
			if cb != nil {
				cb(st)
			}
			return rc
		},
		SetCallback: func(h uintptr, cbPtr, cbData uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.callbackPtr = cbPtr
			st.callbackData = cbData
			return abi.StatusOK
		},
		StartCallback: func(h uintptr, ct abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.startedCBs[ct] = true
			return abi.StatusOK
		},
		StopCallback: func(h uintptr, ct abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.stoppedCBs[ct] = true
			return abi.StatusOK
		},
		GetModelStatus: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.modelStatus
		},
		GetObjectiveValue: func(h uintptr) float64 {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.objective
		},
		GetSolution: func(h uintptr, colVal, colDual, rowVal, rowDual *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if st.getSolutionRC == abi.StatusError {
				return abi.StatusError
			}
			if colVal != nil && len(st.colValues) > 0 {
				copy(unsafe.Slice(colVal, len(st.cols)), st.colValues)
			}
			if colDual != nil && len(st.colDuals) > 0 {
				copy(unsafe.Slice(colDual, len(st.cols)), st.colDuals)
			}
			if rowVal != nil && len(st.rowValues) > 0 {
				copy(unsafe.Slice(rowVal, len(st.rows)), st.rowValues)
			}
			if rowDual != nil && len(st.rowDuals) > 0 {
				copy(unsafe.Slice(rowDual, len(st.rows)), st.rowDuals)
			}
			return abi.StatusOK
		},
		GetRunTime: func(uintptr) float64 { return 0.012 },
		GetIntInfoValue: func(h uintptr, info *byte, value *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			switch abi.GoString(info) {
			case "primal_solution_status":
				*value = st.primalStatus
			case "dual_solution_status":
				*value = st.dualStatus
			case "simplex_iteration_count":
				*value = 5
			case "ipm_iteration_count":
				*value = 0
			default:
				return abi.StatusError
			}
			return abi.StatusOK
		},
		GetInt64InfoValue: func(h uintptr, info *byte, value *int64) abi.HighsInt {
			if abi.GoString(info) == "mip_node_count" {
				*value = 3
				return abi.StatusOK
			}
			return abi.StatusError
		},
		GetDoubleInfoValue: func(h uintptr, info *byte, value *float64) abi.HighsInt {
			switch abi.GoString(info) {
			case "mip_gap":
				*value = 0.0
			case "mip_dual_bound":
				*value = 42.0
			default:
				return abi.StatusError
			}
			return abi.StatusOK
		},
	}
	return b
}

func newFakeAPI() *abi.API {
	return newFakeBackend().api
}

func TestModelMockDefaultsAndLifecycle(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")

	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	st := b.models[m.handle]

	if st.boolOpts["output_flag"] != 0 {
		t.Fatalf("default output_flag = %d, want 0", st.boolOpts["output_flag"])
	}
	if st.intOpts["threads"] != 1 {
		t.Fatalf("default threads = %d, want 1", st.intOpts["threads"])
	}

	// Idempotent Close.
	if err := m.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if st.destroyCount != 1 {
		t.Fatalf("destroyCount = %d, want 1", st.destroyCount)
	}

	// Post-close operations must return ErrClosed.
	if _, err := m.AddVar(0, 1, 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("AddVar after Close = %v, want ErrClosed", err)
	}
	if _, err := m.AddConstraint(0, 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("AddConstraint after Close = %v, want ErrClosed", err)
	}
	if err := m.SetObjectiveSense(Maximize); !errors.Is(err, ErrClosed) {
		t.Fatalf("SetObjectiveSense after Close = %v, want ErrClosed", err)
	}
	if err := m.SetTimeLimit(time.Second); !errors.Is(err, ErrClosed) {
		t.Fatalf("SetTimeLimit after Close = %v, want ErrClosed", err)
	}
	if _, err := m.Solve(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Solve after Close = %v, want ErrClosed", err)
	}
}

func TestModelMockValidationAndDuplicateTermMerging(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	// Invalid inputs.
	if _, err := m.AddVar(math.NaN(), 1, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN lower bound err = %v, want ErrInvalidInput", err)
	}
	if _, err := m.AddVar(0, 1, math.Inf(1)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Inf cost err = %v, want ErrInvalidInput", err)
	}
	if _, err := m.AddVar(math.Inf(1), 10, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("+Inf lower bound err = %v, want ErrInvalidInput", err)
	}
	if _, err := m.AddVar(0, math.Inf(-1), 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("-Inf upper bound err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetTimeLimit(-time.Second); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative time limit err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetThreads(-1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative threads err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetMIPRelGap(math.NaN()); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN mip_rel_gap err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetObjectiveSense(SenseUnknown); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SenseUnknown err = %v, want ErrInvalidInput", err)
	}

	x, err := m.AddContinuousVar(math.Inf(-1), math.Inf(1), 1)
	if err != nil {
		t.Fatalf("AddContinuousVar x: %v", err)
	}
	y, err := m.AddBinaryVar(2)
	if err != nil {
		t.Fatalf("AddBinaryVar y: %v", err)
	}
	z, err := m.AddIntVar(0, 5, 3)
	if err != nil {
		t.Fatalf("AddIntVar z: %v", err)
	}

	// Out-of-range variable in term must return ErrInvalidInput.
	if _, err := m.AddLE(10, Term{Var: Var(99), Coeff: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out-of-range term err = %v, want ErrInvalidInput", err)
	}

	// Duplicate variables in AddConstraint must be merged and sorted; exact-zero sums dropped.
	_, err = m.AddLE(10,
		Term{Var: z, Coeff: 1.5},
		Term{Var: x, Coeff: 2.0},
		Term{Var: y, Coeff: 3.0},
		Term{Var: x, Coeff: -0.5},
		Term{Var: y, Coeff: -3.0}, // cancels y to 0
	)
	if err != nil {
		t.Fatalf("AddLE with duplicates: %v", err)
	}

	st := b.models[m.handle]
	if len(st.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(st.rows))
	}
	gotIdx := st.rows[0].indices
	gotVal := st.rows[0].values
	if len(gotIdx) != 2 || gotIdx[0] != 0 || gotIdx[1] != 2 || gotVal[0] != 1.5 || gotVal[1] != 1.5 {
		t.Fatalf("merged row = idx:%v val:%v, want idx:[0 2] val:[1.5 1.5]", gotIdx, gotVal)
	}
}

func TestModelMockContextDeadlineCancelAndSolutionOwnership(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel(WithTimeLimit(10 * time.Second))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	x, _ := m.AddContinuousVar(0, 10, 1)
	_, _ = m.AddLE(5, Term{Var: x, Coeff: 1})

	st := b.models[m.handle]
	st.objective = 3.5
	st.colValues = []float64{3.5}
	st.colDuals = []float64{0.0}
	st.rowValues = []float64{3.5}
	st.rowDuals = []float64{1.0}

	// nil ctx must return ErrInvalidInput without running.
	if _, err := m.Solve(nil); !errors.Is(err, ErrInvalidInput) { //nolint:staticcheck
		t.Fatalf("Solve(nil) err = %v, want ErrInvalidInput", err)
	}
	if st.runCount != 0 {
		t.Fatalf("runCount = %d after nil ctx, want 0", st.runCount)
	}

	// Pre-canceled ctx must return context.Canceled without running.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Solve(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Solve(canceled) err = %v, want context.Canceled", err)
	}
	if st.runCount != 0 {
		t.Fatalf("runCount = %d after canceled ctx, want 0", st.runCount)
	}

	// Deadline tighter than configured 10s must tighten time_limit, then restore 10s afterwards.
	st.timeLimitLog = nil
	ctx, cancelTimeout := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelTimeout()

	sol, err := m.Solve(ctx)
	if err != nil {
		t.Fatalf("Solve with deadline: %v", err)
	}
	if len(st.timeLimitLog) != 2 {
		t.Fatalf("timeLimitLog = %v, want [tightened, restored]", st.timeLimitLog)
	}
	if st.timeLimitLog[0] <= 0 || st.timeLimitLog[0] > 2.1 {
		t.Fatalf("tightened time_limit = %v, expected in (0, 2.1]", st.timeLimitLog[0])
	}
	if st.timeLimitLog[1] != 10.0 {
		t.Fatalf("restored time_limit = %v, want 10.0", st.timeLimitLog[1])
	}
	if st.callbackPtr != 0 || st.callbackData != 0 {
		t.Fatalf("callback was not detached after Solve: ptr=%x data=%x", st.callbackPtr, st.callbackData)
	}
	if st.zeroClocks != 1 {
		t.Fatalf("zeroClocks = %d, want 1", st.zeroClocks)
	}

	// Close model and verify Solution remains intact in Go-owned memory.
	_ = m.Close()
	if !sol.IsOptimal() || !sol.HasPrimalSolution() || sol.Value(x) != 3.5 || sol.Objective != 3.5 {
		t.Fatalf("unexpected solution after Close: %+v", sol)
	}
}

func TestModelMockGetSolutionErrorHandledCleanly(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()
	_, _ = m.AddContinuousVar(0, 1, 1)

	st := b.models[m.handle]
	st.modelStatus = abi.ModelStatusInfeasible
	st.primalStatus = abi.SolutionStatusNone
	st.dualStatus = abi.SolutionStatusNone
	st.getSolutionRC = abi.StatusError

	sol, err := m.Solve(context.Background())
	if err != nil {
		t.Fatalf("infeasible Solve returned error: %v", err)
	}
	if sol.Status != ModelStatusInfeasible {
		t.Fatalf("Status = %v, want Infeasible", sol.Status)
	}
	if sol.HasPrimalSolution() || sol.ColValues != nil {
		t.Fatalf("expected nil primal solution on infeasible model, got %+v", sol)
	}
}

func TestModelMockConcurrentMutexSerialization(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	var wg sync.WaitGroup
	var added atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.AddContinuousVar(0, 10, 1); err == nil {
				added.Add(1)
			}
			_, _ = m.Solve(context.Background())
		}()
	}
	wg.Wait()

	n, err := m.NumVars()
	if err != nil {
		t.Fatalf("NumVars: %v", err)
	}
	if int32(n) != added.Load() || n != 16 {
		t.Fatalf("NumVars = %d, added = %d, want 16", n, added.Load())
	}
}
