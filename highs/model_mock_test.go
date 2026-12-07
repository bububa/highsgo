package highs

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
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

	// P0 mock state
	releaseMemoryCount int
	setSolColVal       []float64
	setSolRowVal       []float64
	setSolColDual      []float64
	setSolRowDual      []float64
	sparseIdx          []abi.HighsInt
	sparseVal          []float64
	getBasisRC         abi.HighsInt
	basisCol           []abi.HighsInt
	basisRow           []abi.HighsInt
	basisValid         abi.HighsInt
	logicalBasisCount  int
	modelName          string
	colNames           map[abi.HighsInt]string
	rowNames           map[abi.HighsInt]string
	ioCalls            []string

	// P1 mock state
	iisColIdx      []abi.HighsInt
	iisColBound    []abi.HighsInt
	iisRowIdx      []abi.HighsInt
	iisRowBound    []abi.HighsInt
	iisColStatus   []abi.HighsInt
	iisRowStatus   []abi.HighsInt
	feasRelaxCalls int
	hasPrimalRay   bool
	primalRay      []float64
	hasDualRay     bool
	dualRay        []float64
	hasDualUnbDir  bool
	dualUnbDir     []float64
	linearObjs     []LinearObjective
	cbSolValues    []float64
	cbSparseIdx    []abi.HighsInt
	cbSparseVal    []float64
	cbRepairCalls  int

	// P2 mock state
	resetOptCount    int
	presolveCount    int
	postsolveCount   int
	crossoverCount   int
	scaleColCalls    int
	scaleRowCalls    int
	oracleDim        abi.HighsInt
	oracleToken      uintptr
	checkOracleCount int

	// P3 mock state
	ensureColwiseCount int
	ensureRowwiseCount int
	hessianDim         abi.HighsInt
	hessianNz          abi.HighsInt
}

type fakeBackend struct {
	mu                     sync.Mutex
	nextID                 uintptr
	models                 map[uintptr]*fakeModelState
	verBuf                 []byte
	gitHashBuf             []byte
	api                    *abi.API
	resetSchedulerCalls    int
	resetSchedulerBlocking abi.HighsInt
	schedulerNumThreads    abi.HighsInt
	initExtrasCalls        int
	initExtrasDir          string
	initExtrasSearch       abi.HighsInt
}

func newFakeBackend() *fakeBackend {
	b := &fakeBackend{
		models:              make(map[uintptr]*fakeModelState),
		verBuf:              append([]byte(abi.PinnedVersion), 0),
		gitHashBuf:          append([]byte("ae2dc9ee9"), 0),
		schedulerNumThreads: 1,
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
		GitHash:      func() *byte { return &b.gitHashBuf[0] },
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
				basisValid:   abi.BasisValidityValid,
				colNames:     make(map[abi.HighsInt]string),
				rowNames:     make(map[abi.HighsInt]string),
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
		ReleaseMemory: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.releaseMemoryCount++
			return abi.StatusOK
		},
		ResetThreadScheduler: func(blocking abi.HighsInt) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.resetSchedulerCalls++
			b.resetSchedulerBlocking = blocking
			b.schedulerNumThreads = 0
		},
		GetThreadSchedulerNumThreads: func() abi.HighsInt {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.schedulerNumThreads
		},
		InitializeExtras: func(dir *byte, searchIfEmpty abi.HighsInt) abi.HighsInt {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.initExtrasCalls++
			b.initExtrasDir = abi.GoString(dir)
			b.initExtrasSearch = searchIfEmpty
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
		AddRows: func(h uintptr, numNewRow abi.HighsInt, lower, upper *float64, numNewNz abi.HighsInt, starts, index *abi.HighsInt, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			n := int(numNewRow)
			loSlice := unsafe.Slice(lower, n)
			hiSlice := unsafe.Slice(upper, n)
			stSlice := unsafe.Slice(starts, n)
			var idxSlice []abi.HighsInt
			var valSlice []float64
			if numNewNz > 0 {
				idxSlice = unsafe.Slice(index, int(numNewNz))
				valSlice = unsafe.Slice(value, int(numNewNz))
			}
			for i := 0; i < n; i++ {
				start := int(stSlice[i])
				end := int(numNewNz)
				if i+1 < n {
					end = int(stSlice[i+1])
				}
				row := fakeRow{lower: loSlice[i], upper: hiSlice[i]}
				if end > start {
					row.indices = append([]abi.HighsInt(nil), idxSlice[start:end]...)
					row.values = append([]float64(nil), valSlice[start:end]...)
				}
				st.rows = append(st.rows, row)
			}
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
		PassHessian: func(h uintptr, dim, numNz, format abi.HighsInt, starts, idx *abi.HighsInt, val *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.hessianDim = dim
			st.hessianNz = numNz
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
		ChangeColsIntegralityBySet: func(h uintptr, n abi.HighsInt, set, integrality *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			s := unsafe.Slice(set, int(n))
			v := unsafe.Slice(integrality, int(n))
			for i := 0; i < int(n); i++ {
				st.cols[s[i]].varType = v[i]
			}
			return abi.StatusOK
		},
		ClearIntegrality: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			for i := range st.cols {
				st.cols[i].varType = abi.VarTypeContinuous
			}
			return abi.StatusOK
		},
		ChangeColsCostBySet: func(h uintptr, n abi.HighsInt, set *abi.HighsInt, cost *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			s := unsafe.Slice(set, int(n))
			c := unsafe.Slice(cost, int(n))
			for i := 0; i < int(n); i++ {
				st.cols[s[i]].cost = c[i]
			}
			return abi.StatusOK
		},
		ChangeColsBoundsBySet: func(h uintptr, n abi.HighsInt, set *abi.HighsInt, lower, upper *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			s := unsafe.Slice(set, int(n))
			lo := unsafe.Slice(lower, int(n))
			hi := unsafe.Slice(upper, int(n))
			for i := 0; i < int(n); i++ {
				st.cols[s[i]].lower = lo[i]
				st.cols[s[i]].upper = hi[i]
			}
			return abi.StatusOK
		},
		ChangeRowsBoundsBySet: func(h uintptr, n abi.HighsInt, set *abi.HighsInt, lower, upper *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			s := unsafe.Slice(set, int(n))
			lo := unsafe.Slice(lower, int(n))
			hi := unsafe.Slice(upper, int(n))
			for i := 0; i < int(n); i++ {
				st.rows[s[i]].lower = lo[i]
				st.rows[s[i]].upper = hi[i]
			}
			return abi.StatusOK
		},
		DeleteColsByRange: func(h uintptr, fromCol, toCol abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.cols = append(st.cols[:fromCol], st.cols[toCol+1:]...)
			return abi.StatusOK
		},
		DeleteColsBySet: func(h uintptr, n abi.HighsInt, set *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			del := make(map[int]bool)
			for _, idx := range unsafe.Slice(set, int(n)) {
				del[int(idx)] = true
			}
			kept := st.cols[:0]
			for i, c := range st.cols {
				if !del[i] {
					kept = append(kept, c)
				}
			}
			st.cols = kept
			return abi.StatusOK
		},
		DeleteRowsByRange: func(h uintptr, fromRow, toRow abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.rows = append(st.rows[:fromRow], st.rows[toRow+1:]...)
			return abi.StatusOK
		},
		DeleteRowsBySet: func(h uintptr, n abi.HighsInt, set *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			del := make(map[int]bool)
			for _, idx := range unsafe.Slice(set, int(n)) {
				del[int(idx)] = true
			}
			kept := st.rows[:0]
			for i, r := range st.rows {
				if !del[i] {
					kept = append(kept, r)
				}
			}
			st.rows = kept
			return abi.StatusOK
		},
		PassModelName: func(h uintptr, name *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.modelName = abi.GoString(name)
			return abi.StatusOK
		},
		PassColName: func(h uintptr, col abi.HighsInt, name *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.colNames[col] = abi.GoString(name)
			return abi.StatusOK
		},
		PassRowName: func(h uintptr, row abi.HighsInt, name *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.rowNames[row] = abi.GoString(name)
			return abi.StatusOK
		},
		GetColName: func(h uintptr, col abi.HighsInt, name *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.colNames[col]
			if !ok {
				return abi.StatusError
			}
			dst := unsafe.Slice(name, abi.MaxStringLength)
			n := copy(dst[:abi.MaxStringLength-1], v)
			dst[n] = 0
			return abi.StatusOK
		},
		GetRowName: func(h uintptr, row abi.HighsInt, name *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			v, ok := st.rowNames[row]
			if !ok {
				return abi.StatusError
			}
			dst := unsafe.Slice(name, abi.MaxStringLength)
			n := copy(dst[:abi.MaxStringLength-1], v)
			dst[n] = 0
			return abi.StatusOK
		},
		GetColByName: func(h uintptr, name *byte, col *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			want := abi.GoString(name)
			for idx, v := range st.colNames {
				if v == want {
					*col = idx
					return abi.StatusOK
				}
			}
			return abi.StatusError
		},
		GetRowByName: func(h uintptr, name *byte, row *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			want := abi.GoString(name)
			for idx, v := range st.rowNames {
				if v == want {
					*row = idx
					return abi.StatusOK
				}
			}
			return abi.StatusError
		},
		ReadModel: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "ReadModel:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WriteModel: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WriteModel:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WritePresolvedModel: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WritePresolvedModel:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WriteSolution: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WriteSolution:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WriteSolutionPretty: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WriteSolutionPretty:"+abi.GoString(filename))
			return abi.StatusOK
		},
		ReadOptions: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "ReadOptions:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WriteOptions: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WriteOptions:"+abi.GoString(filename))
			return abi.StatusOK
		},
		WriteOptionsDeviations: func(h uintptr, filename *byte) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ioCalls = append(st.ioCalls, "WriteOptionsDeviations:"+abi.GoString(filename))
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
		GetCallbackDataOutItem: func(dataOut unsafe.Pointer, itemName *byte) unsafe.Pointer {
			if dataOut == nil {
				return nil
			}
			m := *(*map[string]unsafe.Pointer)(dataOut)
			return m[abi.GoString(itemName)]
		},
		SetCallbackSolution: func(dataIn *abi.CallbackDataIn, numEntries abi.HighsInt, value *float64) abi.HighsInt {
			if dataIn == nil {
				return abi.StatusError
			}
			// Store on first model for inspection in unit tests.
			b.mu.Lock()
			st := b.models[1]
			b.mu.Unlock()
			if st != nil && value != nil && numEntries > 0 {
				st.mu.Lock()
				st.cbSolValues = append([]float64(nil), unsafe.Slice(value, int(numEntries))...)
				st.mu.Unlock()
			}
			return abi.StatusOK
		},
		SetCallbackSparseSolution: func(dataIn *abi.CallbackDataIn, numEntries abi.HighsInt, index *abi.HighsInt, value *float64) abi.HighsInt {
			if dataIn == nil {
				return abi.StatusError
			}
			b.mu.Lock()
			st := b.models[1]
			b.mu.Unlock()
			if st != nil && numEntries > 0 {
				st.mu.Lock()
				st.cbSparseIdx = append([]abi.HighsInt(nil), unsafe.Slice(index, int(numEntries))...)
				st.cbSparseVal = append([]float64(nil), unsafe.Slice(value, int(numEntries))...)
				st.mu.Unlock()
			}
			return abi.StatusOK
		},
		RepairCallbackSolution: func(dataIn *abi.CallbackDataIn) abi.HighsInt {
			if dataIn == nil {
				return abi.StatusError
			}
			b.mu.Lock()
			st := b.models[1]
			b.mu.Unlock()
			if st != nil {
				st.mu.Lock()
				st.cbRepairCalls++
				st.mu.Unlock()
			}
			return abi.StatusOK
		},
		AddLinearObjective: func(h uintptr, weight, offset float64, coefficients *float64, absTol, relTol float64, priority abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			var coeffs []float64
			if coefficients != nil && len(st.cols) > 0 {
				coeffs = append([]float64(nil), unsafe.Slice(coefficients, len(st.cols))...)
			}
			st.linearObjs = append(st.linearObjs, LinearObjective{
				Weight:       weight,
				Offset:       offset,
				Coeffs:       coeffs,
				AbsTolerance: absTol,
				RelTolerance: relTol,
				Priority:     int(priority),
			})
			return abi.StatusOK
		},
		PassLinearObjectives: func(h uintptr, numObj abi.HighsInt, weight, offset, coefficients, absTol, relTol *float64, priority *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			n := int(numObj)
			nc := len(st.cols)
			ws := unsafe.Slice(weight, n)
			os := unsafe.Slice(offset, n)
			at := unsafe.Slice(absTol, n)
			rt := unsafe.Slice(relTol, n)
			ps := unsafe.Slice(priority, n)
			var cs []float64
			if coefficients != nil && n*nc > 0 {
				cs = unsafe.Slice(coefficients, n*nc)
			}
			st.linearObjs = make([]LinearObjective, n)
			for i := 0; i < n; i++ {
				var row []float64
				if nc > 0 {
					row = append([]float64(nil), cs[i*nc:(i+1)*nc]...)
				}
				st.linearObjs[i] = LinearObjective{
					Weight:       ws[i],
					Offset:       os[i],
					Coeffs:       row,
					AbsTolerance: at[i],
					RelTolerance: rt[i],
					Priority:     int(ps[i]),
				}
			}
			return abi.StatusOK
		},
		ClearLinearObjectives: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.linearObjs = nil
			return abi.StatusOK
		},
		GetIis: func(h uintptr, iisNumCol, iisNumRow, colIndex, rowIndex, colBound, rowBound, colStatus, rowStatus *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*iisNumCol = abi.HighsInt(len(st.iisColIdx))
			*iisNumRow = abi.HighsInt(len(st.iisRowIdx))
			if colIndex != nil && len(st.iisColIdx) > 0 {
				copy(unsafe.Slice(colIndex, len(st.cols)), st.iisColIdx)
			}
			if colBound != nil && len(st.iisColBound) > 0 {
				copy(unsafe.Slice(colBound, len(st.cols)), st.iisColBound)
			}
			if rowIndex != nil && len(st.iisRowIdx) > 0 {
				copy(unsafe.Slice(rowIndex, len(st.rows)), st.iisRowIdx)
			}
			if rowBound != nil && len(st.iisRowBound) > 0 {
				copy(unsafe.Slice(rowBound, len(st.rows)), st.iisRowBound)
			}
			if colStatus != nil && len(st.iisColStatus) > 0 {
				copy(unsafe.Slice(colStatus, len(st.cols)), st.iisColStatus)
			}
			if rowStatus != nil && len(st.iisRowStatus) > 0 {
				copy(unsafe.Slice(rowStatus, len(st.rows)), st.iisRowStatus)
			}
			return abi.StatusOK
		},
		FeasibilityRelaxation: func(h uintptr, gLo, gHi, gRHS float64, lLo, lHi, lRHS *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			st.feasRelaxCalls++
			rc := st.runRC
			st.mu.Unlock()
			return rc
		},
		GetPrimalRay: func(h uintptr, hasRay *abi.HighsInt, rayVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if !st.hasPrimalRay {
				*hasRay = 0
				return abi.StatusOK
			}
			*hasRay = 1
			if rayVal != nil && len(st.primalRay) > 0 {
				copy(unsafe.Slice(rayVal, len(st.cols)), st.primalRay)
			}
			return abi.StatusOK
		},
		GetDualRay: func(h uintptr, hasRay *abi.HighsInt, rayVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if !st.hasDualRay {
				*hasRay = 0
				return abi.StatusOK
			}
			*hasRay = 1
			if rayVal != nil && len(st.dualRay) > 0 {
				copy(unsafe.Slice(rayVal, len(st.rows)), st.dualRay)
			}
			return abi.StatusOK
		},
		GetDualUnboundednessDirection: func(h uintptr, hasDir *abi.HighsInt, dirVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if !st.hasDualUnbDir {
				*hasDir = 0
				return abi.StatusOK
			}
			*hasDir = 1
			if dirVal != nil && len(st.dualUnbDir) > 0 {
				copy(unsafe.Slice(dirVal, len(st.cols)), st.dualUnbDir)
			}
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
		SetSolution: func(h uintptr, colVal, rowVal, colDual, rowDual *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.setSolColVal = nil
			st.setSolRowVal = nil
			st.setSolColDual = nil
			st.setSolRowDual = nil
			if colVal != nil && len(st.cols) > 0 {
				st.setSolColVal = append([]float64(nil), unsafe.Slice(colVal, len(st.cols))...)
			}
			if rowVal != nil && len(st.rows) > 0 {
				st.setSolRowVal = append([]float64(nil), unsafe.Slice(rowVal, len(st.rows))...)
			}
			if colDual != nil && len(st.cols) > 0 {
				st.setSolColDual = append([]float64(nil), unsafe.Slice(colDual, len(st.cols))...)
			}
			if rowDual != nil && len(st.rows) > 0 {
				st.setSolRowDual = append([]float64(nil), unsafe.Slice(rowDual, len(st.rows))...)
			}
			return abi.StatusOK
		},
		SetSparseSolution: func(h uintptr, numEntries abi.HighsInt, index *abi.HighsInt, value *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.sparseIdx = append([]abi.HighsInt(nil), unsafe.Slice(index, int(numEntries))...)
			st.sparseVal = append([]float64(nil), unsafe.Slice(value, int(numEntries))...)
			return abi.StatusOK
		},
		GetBasis: func(h uintptr, colStatus, rowStatus *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if st.getBasisRC == abi.StatusError {
				return abi.StatusError
			}
			if colStatus != nil && len(st.basisCol) > 0 {
				copy(unsafe.Slice(colStatus, len(st.cols)), st.basisCol)
			}
			if rowStatus != nil && len(st.basisRow) > 0 {
				copy(unsafe.Slice(rowStatus, len(st.rows)), st.basisRow)
			}
			return abi.StatusOK
		},
		SetBasis: func(h uintptr, colStatus, rowStatus *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.basisCol = nil
			st.basisRow = nil
			if colStatus != nil && len(st.cols) > 0 {
				st.basisCol = append([]abi.HighsInt(nil), unsafe.Slice(colStatus, len(st.cols))...)
			}
			if rowStatus != nil && len(st.rows) > 0 {
				st.basisRow = append([]abi.HighsInt(nil), unsafe.Slice(rowStatus, len(st.rows))...)
			}
			return abi.StatusOK
		},
		SetLogicalBasis: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.logicalBasisCount++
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
			case "basis_validity":
				*value = st.basisValid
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
		ResetOptions: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.resetOptCount++
			return abi.StatusOK
		},
		GetNumOptions: func(uintptr) abi.HighsInt { return 42 },
		GetOptionType: func(h uintptr, option *byte, optType *abi.HighsInt) abi.HighsInt {
			switch abi.GoString(option) {
			case "output_flag":
				*optType = abi.OptionTypeBool
			case "threads":
				*optType = abi.OptionTypeInt
			case "time_limit":
				*optType = abi.OptionTypeDouble
			case "presolve":
				*optType = abi.OptionTypeString
			default:
				return abi.StatusError
			}
			return abi.StatusOK
		},
		GetBoolOptionValues: func(h uintptr, option *byte, cur, def *abi.HighsInt) abi.HighsInt {
			*cur, *def = 0, 1
			return abi.StatusOK
		},
		GetIntOptionValues: func(h uintptr, option *byte, cur, minV, maxV, def *abi.HighsInt) abi.HighsInt {
			*cur, *minV, *maxV, *def = 1, 0, 64, 0
			return abi.StatusOK
		},
		GetDoubleOptionValues: func(h uintptr, option *byte, cur, minV, maxV, def *float64) abi.HighsInt {
			*cur, *minV, *maxV, *def = 10, 0, math.Inf(1), math.Inf(1)
			return abi.StatusOK
		},
		GetStringOptionValues: func(h uintptr, option *byte, cur, def *byte) abi.HighsInt {
			copy(unsafe.Slice(cur, abi.MaxStringLength), "on\x00")
			copy(unsafe.Slice(def, abi.MaxStringLength), "choose\x00")
			return abi.StatusOK
		},
		GetRanging: func(h uintptr,
			ccuV, ccuO *float64, ccuI, ccuOut *abi.HighsInt,
			ccdV, ccdO *float64, ccdI, ccdOut *abi.HighsInt,
			cbuV, cbuO *float64, cbuI, cbuOut *abi.HighsInt,
			cbdV, cbdO *float64, cbdI, cbdOut *abi.HighsInt,
			rbuV, rbuO *float64, rbuI, rbuOut *abi.HighsInt,
			rbdV, rbdO *float64, rbdI, rbdOut *abi.HighsInt,
		) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if len(st.cols) > 0 && ccuV != nil {
				unsafe.Slice(ccuV, len(st.cols))[0] = 5.0
			}
			if len(st.rows) > 0 && rbuV != nil {
				unsafe.Slice(rbuV, len(st.rows))[0] = 10.0
			}
			return abi.StatusOK
		},
		Presolve: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.presolveCount++
			return abi.StatusOK
		},
		Postsolve: func(h uintptr, colVal, colDual, rowDual *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.postsolveCount++
			return abi.StatusOK
		},
		Crossover: func(h uintptr, numCol, numRow abi.HighsInt, colVal, colDual, rowDual *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.crossoverCount++
			return abi.StatusOK
		},
		ScaleCol: func(h uintptr, col abi.HighsInt, factor float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.scaleColCalls++
			return abi.StatusOK
		},
		ScaleRow: func(h uintptr, row abi.HighsInt, factor float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.scaleRowCalls++
			return abi.StatusOK
		},
		GetObjectiveSense: func(h uintptr, sense *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*sense = st.sense
			return abi.StatusOK
		},
		GetObjectiveOffset: func(h uintptr, offset *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*offset = st.offset
			return abi.StatusOK
		},
		GetColIntegrality: func(h uintptr, col abi.HighsInt, integrality *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*integrality = st.cols[col].varType
			return abi.StatusOK
		},
		GetHessianNumNz:    func(uintptr) abi.HighsInt { return 0 },
		GetPresolvedNumCol: func(h uintptr) abi.HighsInt { return abi.HighsInt(len(get(h).cols)) },
		GetPresolvedNumRow: func(h uintptr) abi.HighsInt { return abi.HighsInt(len(get(h).rows)) },
		GetPresolvedNumNz:  func(uintptr) abi.HighsInt { return 0 },
		GetPresolvedColName: func(h uintptr, col abi.HighsInt, name *byte) abi.HighsInt {
			copy(unsafe.Slice(name, abi.MaxStringLength), "pcol0\x00")
			return abi.StatusOK
		},
		GetPresolvedRowName: func(h uintptr, row abi.HighsInt, name *byte) abi.HighsInt {
			copy(unsafe.Slice(name, abi.MaxStringLength), "prow0\x00")
			return abi.StatusOK
		},
		GetModel: func(h uintptr, aFmt, qFmt abi.HighsInt, nc, nr, nnz, qnnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64, qs, qi *abi.HighsInt, qv *float64, integ *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*nc = abi.HighsInt(len(st.cols))
			*nr = abi.HighsInt(len(st.rows))
			*nnz = 0
			*qnnz = 0
			*sense = st.sense
			*off = st.offset
			return abi.StatusOK
		},
		GetLp: func(h uintptr, aFmt abi.HighsInt, nc, nr, nnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64, integ *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*nc = abi.HighsInt(len(st.cols))
			*nr = abi.HighsInt(len(st.rows))
			*nnz = 0
			*sense = st.sense
			*off = st.offset
			return abi.StatusOK
		},
		GetPresolvedLp: func(h uintptr, aFmt abi.HighsInt, nc, nr, nnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64, integ *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*nc = abi.HighsInt(len(st.cols))
			*nr = abi.HighsInt(len(st.rows))
			*nnz = 0
			*sense = st.sense
			*off = st.offset
			return abi.StatusOK
		},
		GetFixedLp: func(h uintptr, aFmt abi.HighsInt, nc, nr, nnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			*nc = abi.HighsInt(len(st.cols))
			*nr = abi.HighsInt(len(st.rows))
			*nnz = 0
			*sense = st.sense
			*off = st.offset
			return abi.StatusOK
		},
		GetBasicVariables: func(h uintptr, bv *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			if len(st.rows) > 0 && bv != nil {
				unsafe.Slice(bv, len(st.rows))[0] = 0
			}
			return abi.StatusOK
		},
		GetBasisInverseRow: func(h uintptr, row abi.HighsInt, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = 1.0
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		GetBasisInverseCol: func(h uintptr, col abi.HighsInt, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = 1.0
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		GetBasisSolve: func(h uintptr, rhs, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = unsafe.Slice(rhs, 1)[0]
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		GetBasisTransposeSolve: func(h uintptr, rhs, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = unsafe.Slice(rhs, 1)[0]
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		GetReducedRow: func(h uintptr, row abi.HighsInt, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = 2.0
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		GetReducedColumn: func(h uintptr, col abi.HighsInt, vec *float64, nz, idx *abi.HighsInt) abi.HighsInt {
			*nz = 1
			unsafe.Slice(vec, 1)[0] = 3.0
			unsafe.Slice(idx, 1)[0] = 0
			return abi.StatusOK
		},
		PassHessianOracle: func(h uintptr, dim abi.HighsInt, cbPtr, token uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.oracleDim = dim
			st.oracleToken = token
			return abi.StatusOK
		},
		CheckHessianOracle: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.checkOracleCount++
			return abi.StatusOK
		},
		GetIisLp: func(h uintptr, aFmt abi.HighsInt, nc, nr, nnz, sense *abi.HighsInt, off, cc, cl, cu, rl, ru *float64, as, ai *abi.HighsInt, av *float64, integ *abi.HighsInt) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			nCol := len(st.iisColIdx)
			nRow := len(st.iisRowIdx)
			*nc = abi.HighsInt(nCol)
			*nr = abi.HighsInt(nRow)
			*nnz = 0
			if nCol > 0 && nRow > 0 {
				*nnz = 1
			}
			*sense = st.sense
			*off = st.offset
			if nCol > 0 && cc != nil {
				ccSlice := unsafe.Slice(cc, nCol)
				clSlice := unsafe.Slice(cl, nCol)
				cuSlice := unsafe.Slice(cu, nCol)
				for i, cIdx := range st.iisColIdx {
					ccSlice[i] = st.cols[cIdx].cost
					clSlice[i] = st.cols[cIdx].lower
					cuSlice[i] = st.cols[cIdx].upper
				}
			}
			if nRow > 0 && rl != nil {
				rlSlice := unsafe.Slice(rl, nRow)
				ruSlice := unsafe.Slice(ru, nRow)
				for i, rIdx := range st.iisRowIdx {
					rlSlice[i] = st.rows[rIdx].lower
					ruSlice[i] = st.rows[rIdx].upper
				}
			}
			if *nnz > 0 && as != nil && ai != nil && av != nil {
				unsafe.Slice(as, 1)[0] = 0
				unsafe.Slice(ai, 1)[0] = 0
				unsafe.Slice(av, 1)[0] = 1.0
			}
			return abi.StatusOK
		},
		GetColsByRange: func(h uintptr, fromCol, toCol abi.HighsInt, nc *abi.HighsInt, costs, lowers, uppers *float64, nnz, mStart, mIdx *abi.HighsInt, mVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			count := int(toCol-fromCol) + 1
			*nc = abi.HighsInt(count)
			cSlice := unsafe.Slice(costs, count)
			lSlice := unsafe.Slice(lowers, count)
			uSlice := unsafe.Slice(uppers, count)
			var nzIdx []abi.HighsInt
			var nzVal []float64
			starts := make([]abi.HighsInt, count)
			for i := 0; i < count; i++ {
				col := fromCol + abi.HighsInt(i)
				cSlice[i] = st.cols[col].cost
				lSlice[i] = st.cols[col].lower
				uSlice[i] = st.cols[col].upper
				starts[i] = abi.HighsInt(len(nzIdx))
				for rIdx, r := range st.rows {
					for k, ci := range r.indices {
						if ci == col {
							nzIdx = append(nzIdx, abi.HighsInt(rIdx))
							nzVal = append(nzVal, r.values[k])
						}
					}
				}
			}
			*nnz = abi.HighsInt(len(nzIdx))
			if mStart != nil {
				copy(unsafe.Slice(mStart, count), starts)
			}
			if len(nzIdx) > 0 && mIdx != nil && mVal != nil {
				copy(unsafe.Slice(mIdx, len(nzIdx)), nzIdx)
				copy(unsafe.Slice(mVal, len(nzVal)), nzVal)
			}
			return abi.StatusOK
		},
		GetColsBySet: func(h uintptr, n abi.HighsInt, set, nc *abi.HighsInt, costs, lowers, uppers *float64, nnz, mStart, mIdx *abi.HighsInt, mVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			count := int(n)
			setSlice := unsafe.Slice(set, count)
			*nc = n
			cSlice := unsafe.Slice(costs, count)
			lSlice := unsafe.Slice(lowers, count)
			uSlice := unsafe.Slice(uppers, count)
			var nzIdx []abi.HighsInt
			var nzVal []float64
			starts := make([]abi.HighsInt, count)
			for i, col := range setSlice {
				cSlice[i] = st.cols[col].cost
				lSlice[i] = st.cols[col].lower
				uSlice[i] = st.cols[col].upper
				starts[i] = abi.HighsInt(len(nzIdx))
				for rIdx, r := range st.rows {
					for k, ci := range r.indices {
						if ci == col {
							nzIdx = append(nzIdx, abi.HighsInt(rIdx))
							nzVal = append(nzVal, r.values[k])
						}
					}
				}
			}
			*nnz = abi.HighsInt(len(nzIdx))
			if mStart != nil {
				copy(unsafe.Slice(mStart, count), starts)
			}
			if len(nzIdx) > 0 && mIdx != nil && mVal != nil {
				copy(unsafe.Slice(mIdx, len(nzIdx)), nzIdx)
				copy(unsafe.Slice(mVal, len(nzVal)), nzVal)
			}
			return abi.StatusOK
		},
		GetRowsByRange: func(h uintptr, fromRow, toRow abi.HighsInt, nr *abi.HighsInt, lowers, uppers *float64, nnz, mStart, mIdx *abi.HighsInt, mVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			count := int(toRow-fromRow) + 1
			*nr = abi.HighsInt(count)
			lSlice := unsafe.Slice(lowers, count)
			uSlice := unsafe.Slice(uppers, count)
			var nzIdx []abi.HighsInt
			var nzVal []float64
			starts := make([]abi.HighsInt, count)
			for i := 0; i < count; i++ {
				row := st.rows[fromRow+abi.HighsInt(i)]
				lSlice[i] = row.lower
				uSlice[i] = row.upper
				starts[i] = abi.HighsInt(len(nzIdx))
				nzIdx = append(nzIdx, row.indices...)
				nzVal = append(nzVal, row.values...)
			}
			*nnz = abi.HighsInt(len(nzIdx))
			if mStart != nil {
				copy(unsafe.Slice(mStart, count), starts)
			}
			if len(nzIdx) > 0 && mIdx != nil && mVal != nil {
				copy(unsafe.Slice(mIdx, len(nzIdx)), nzIdx)
				copy(unsafe.Slice(mVal, len(nzVal)), nzVal)
			}
			return abi.StatusOK
		},
		GetRowsBySet: func(h uintptr, n abi.HighsInt, set, nr *abi.HighsInt, lowers, uppers *float64, nnz, mStart, mIdx *abi.HighsInt, mVal *float64) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			count := int(n)
			setSlice := unsafe.Slice(set, count)
			*nr = n
			lSlice := unsafe.Slice(lowers, count)
			uSlice := unsafe.Slice(uppers, count)
			var nzIdx []abi.HighsInt
			var nzVal []float64
			starts := make([]abi.HighsInt, count)
			for i, rIdx := range setSlice {
				row := st.rows[rIdx]
				lSlice[i] = row.lower
				uSlice[i] = row.upper
				starts[i] = abi.HighsInt(len(nzIdx))
				nzIdx = append(nzIdx, row.indices...)
				nzVal = append(nzVal, row.values...)
			}
			*nnz = abi.HighsInt(len(nzIdx))
			if mStart != nil {
				copy(unsafe.Slice(mStart, count), starts)
			}
			if len(nzIdx) > 0 && mIdx != nil && mVal != nil {
				copy(unsafe.Slice(mIdx, len(nzIdx)), nzIdx)
				copy(unsafe.Slice(mVal, len(nzVal)), nzVal)
			}
			return abi.StatusOK
		},
		GetInfoType: func(h uintptr, info *byte, infoType *abi.HighsInt) abi.HighsInt {
			switch abi.GoString(info) {
			case "simplex_iteration_count", "ipm_iteration_count":
				*infoType = abi.InfoTypeInt
				return abi.StatusOK
			case "mip_node_count":
				*infoType = abi.InfoTypeInt64
				return abi.StatusOK
			case "objective_function_value", "mip_gap":
				*infoType = abi.InfoTypeDouble
				return abi.StatusOK
			default:
				return abi.StatusError
			}
		},
		EnsureColwise: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ensureColwiseCount++
			return abi.StatusOK
		},
		EnsureRowwise: func(h uintptr) abi.HighsInt {
			st := get(h)
			st.mu.Lock()
			defer st.mu.Unlock()
			st.ensureRowwiseCount++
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

func TestModelMockWarmStartAndBasis(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 1)
	y, _ := m.AddContinuousVar(0, 10, 2)
	_, _ = m.AddLE(5, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 1})
	st := b.models[m.handle]

	// SetSolution validation.
	if err := m.SetSolution(SolutionInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty SetSolution err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetSolution(SolutionInput{ColValues: []float64{1}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("wrong ColValues len err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetSolution(SolutionInput{ColValues: []float64{math.NaN(), 2}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN ColValues err = %v, want ErrInvalidInput", err)
	}

	// Verify exact C parameter order: (col_value, row_value, col_dual, row_dual).
	err = m.SetSolution(SolutionInput{
		ColValues: []float64{1.1, 2.2},
		RowValues: []float64{3.3},
		ColDuals:  []float64{4.4, 5.5},
		RowDuals:  []float64{6.6},
	})
	if err != nil {
		t.Fatalf("SetSolution valid: %v", err)
	}
	if len(st.setSolColVal) != 2 || st.setSolColVal[0] != 1.1 || st.setSolColVal[1] != 2.2 {
		t.Fatalf("setSolColVal = %v, want [1.1 2.2]", st.setSolColVal)
	}
	if len(st.setSolRowVal) != 1 || st.setSolRowVal[0] != 3.3 {
		t.Fatalf("setSolRowVal = %v, want [3.3]", st.setSolRowVal)
	}
	if len(st.setSolColDual) != 2 || st.setSolColDual[0] != 4.4 || st.setSolColDual[1] != 5.5 {
		t.Fatalf("setSolColDual = %v, want [4.4 5.5]", st.setSolColDual)
	}
	if len(st.setSolRowDual) != 1 || st.setSolRowDual[0] != 6.6 {
		t.Fatalf("setSolRowDual = %v, want [6.6]", st.setSolRowDual)
	}

	// SetSparseSolution duplicate rejection & valid call.
	if err := m.SetSparseSolution(VarValue{Var: x, Value: 1}, VarValue{Var: x, Value: 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate sparse var err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetSparseSolution(VarValue{Var: y, Value: 4.5}); err != nil {
		t.Fatalf("SetSparseSolution valid: %v", err)
	}
	if len(st.sparseIdx) != 1 || st.sparseIdx[0] != 1 || st.sparseVal[0] != 4.5 {
		t.Fatalf("sparse = idx:%v val:%v, want [1] [4.5]", st.sparseIdx, st.sparseVal)
	}

	// Basis extraction & installation, plus StatusError handling.
	st.basisCol = []abi.HighsInt{abi.BasisStatusBasic, abi.BasisStatusLower}
	st.basisRow = []abi.HighsInt{abi.BasisStatusUpper}
	basis, err := m.Basis()
	if err != nil {
		t.Fatalf("Basis: %v", err)
	}
	if len(basis.ColStatus) != 2 || basis.ColStatus[0] != BasisStatusBasic || basis.ColStatus[1] != BasisStatusLower || basis.RowStatus[0] != BasisStatusUpper {
		t.Fatalf("unexpected basis: %+v", basis)
	}
	if err := m.SetBasis(basis); err != nil {
		t.Fatalf("SetBasis: %v", err)
	}
	if err := m.SetBasis(nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SetBasis(nil) err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetLogicalBasis(); err != nil {
		t.Fatalf("SetLogicalBasis: %v", err)
	}
	if st.logicalBasisCount != 1 {
		t.Fatalf("logicalBasisCount = %d, want 1", st.logicalBasisCount)
	}

	st.getBasisRC = abi.StatusError
	if _, err := m.Basis(); !errors.Is(err, ErrNativeCall) {
		t.Fatalf("Basis on StatusError = %v, want ErrNativeCall", err)
	}
}

func TestModelMockFileIOAndNaming(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 1)
	c, _ := m.AddLE(5, Term{Var: x, Coeff: 1})
	st := b.models[m.handle]

	// Invalid empty / NUL paths & names.
	if err := m.WriteModel(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty WriteModel err = %v, want ErrInvalidInput", err)
	}
	if err := m.ReadModel("bad\x00.lp"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NUL ReadModel err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetVarName(Var(9), "bad"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out-of-range SetVarName err = %v, want ErrInvalidInput", err)
	}

	// Naming round-trip.
	if err := m.SetModelName("portfolio"); err != nil {
		t.Fatalf("SetModelName: %v", err)
	}
	if err := m.SetVarName(x, "alloc_x"); err != nil {
		t.Fatalf("SetVarName: %v", err)
	}
	if err := m.SetConstraintName(c, "budget"); err != nil {
		t.Fatalf("SetConstraintName: %v", err)
	}
	if got, err := m.VarName(x); err != nil || got != "alloc_x" {
		t.Fatalf("VarName = (%q, %v), want (alloc_x, nil)", got, err)
	}
	if got, err := m.ConstraintName(c); err != nil || got != "budget" {
		t.Fatalf("ConstraintName = (%q, %v), want (budget, nil)", got, err)
	}
	if v, err := m.VarByName("alloc_x"); err != nil || v != x {
		t.Fatalf("VarByName = (%d, %v), want (%d, nil)", v, err, x)
	}
	if gotC, err := m.ConstraintByName("budget"); err != nil || gotC != c {
		t.Fatalf("ConstraintByName = (%d, %v), want (%d, nil)", gotC, err, c)
	}

	// File I/O wrappers.
	for _, fn := range []func(string) error{
		m.ReadModel, m.WriteModel, m.WritePresolvedModel,
		m.WriteSolution, m.WriteSolutionPretty,
		m.ReadOptions, m.WriteOptions, m.WriteOptionsDeviations,
	} {
		if err := fn("/tmp/test.file"); err != nil {
			t.Fatalf("file IO call failed: %v", err)
		}
	}
	if len(st.ioCalls) != 8 {
		t.Fatalf("ioCalls = %d, want 8", len(st.ioCalls))
	}
}

func TestModelMockBatchModifyDeleteAndMemory(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	vars, err := m.AddVars(
		VarSpec{Lower: 0, Upper: 10, Cost: 1, Type: Integer},
		VarSpec{Lower: 0, Upper: 10, Cost: 2, Type: Integer},
		VarSpec{Lower: 0, Upper: 10, Cost: 3, Type: Continuous},
	)
	if err != nil {
		t.Fatalf("AddVars: %v", err)
	}

	// AddConstraints with duplicate merging and empty-term row.
	cs, err := m.AddConstraints(
		ConstraintSpec{
			Lower: math.Inf(-1),
			Upper: 8,
			Terms: []Term{{Var: vars[1], Coeff: 2}, {Var: vars[0], Coeff: 1}, {Var: vars[1], Coeff: 1}},
		},
		ConstraintSpec{
			Lower: 0,
			Upper: 5,
			Terms: nil,
		},
		ConstraintSpec{
			Lower: 1,
			Upper: math.Inf(1),
			Terms: []Term{{Var: vars[2], Coeff: 4}},
		},
	)
	if err != nil || len(cs) != 3 {
		t.Fatalf("AddConstraints = (%v, %v), want 3 constraints", cs, err)
	}
	st := b.models[m.handle]
	if len(st.rows[0].indices) != 2 || st.rows[0].indices[0] != 0 || st.rows[0].values[1] != 3 {
		t.Fatalf("row 0 merged = idx:%v val:%v, want [0 1] [1 3]", st.rows[0].indices, st.rows[0].values)
	}

	// Bulk modify.
	if err := m.SetVarsCost([]Var{vars[0], vars[2]}, []float64{10, 30}); err != nil {
		t.Fatalf("SetVarsCost: %v", err)
	}
	if st.cols[0].cost != 10 || st.cols[2].cost != 30 {
		t.Fatalf("costs = %v, %v, want 10, 30", st.cols[0].cost, st.cols[2].cost)
	}
	if err := m.SetVarsBounds([]Var{vars[1]}, []float64{2}, []float64{9}); err != nil {
		t.Fatalf("SetVarsBounds: %v", err)
	}
	if st.cols[1].lower != 2 || st.cols[1].upper != 9 {
		t.Fatalf("bounds = [%v, %v], want [2, 9]", st.cols[1].lower, st.cols[1].upper)
	}
	if err := m.SetVarsType([]Var{vars[2]}, []VarType{Integer}); err != nil {
		t.Fatalf("SetVarsType: %v", err)
	}
	if st.cols[2].varType != abi.VarTypeInteger {
		t.Fatalf("varType = %d, want Integer", st.cols[2].varType)
	}
	if err := m.ClearIntegrality(); err != nil {
		t.Fatalf("ClearIntegrality: %v", err)
	}
	if st.cols[0].varType != abi.VarTypeContinuous || st.cols[2].varType != abi.VarTypeContinuous {
		t.Fatalf("ClearIntegrality did not clear all columns")
	}
	if err := m.SetConstraintsBounds([]Constraint{cs[0]}, []float64{0}, []float64{12}); err != nil {
		t.Fatalf("SetConstraintsBounds: %v", err)
	}
	if st.rows[0].lower != 0 || st.rows[0].upper != 12 {
		t.Fatalf("row 0 bounds = [%v, %v], want [0, 12]", st.rows[0].lower, st.rows[0].upper)
	}

	// Bulk delete.
	if err := m.DeleteConstraints(cs[2], cs[2]); err != nil { // duplicate deduplicated
		t.Fatalf("DeleteConstraints: %v", err)
	}
	if n, _ := m.NumConstraints(); n != 2 {
		t.Fatalf("NumConstraints after DeleteConstraints = %d, want 2", n)
	}
	if err := m.DeleteConstraintsByRange(0, 0); err != nil {
		t.Fatalf("DeleteConstraintsByRange: %v", err)
	}
	if n, _ := m.NumConstraints(); n != 1 {
		t.Fatalf("NumConstraints after range delete = %d, want 1", n)
	}
	if err := m.DeleteVars(vars[2]); err != nil {
		t.Fatalf("DeleteVars: %v", err)
	}
	if err := m.DeleteVarsByRange(0, 0); err != nil {
		t.Fatalf("DeleteVarsByRange: %v", err)
	}
	if n, _ := m.NumVars(); n != 1 {
		t.Fatalf("NumVars after deletes = %d, want 1", n)
	}

	// Memory reclamation.
	if err := m.ReleaseMemory(); err != nil {
		t.Fatalf("ReleaseMemory: %v", err)
	}
	if st.releaseMemoryCount != 1 {
		t.Fatalf("releaseMemoryCount = %d, want 1", st.releaseMemoryCount)
	}
	if n, err := lib.ThreadSchedulerNumThreads(); err != nil || n != 1 {
		t.Fatalf("ThreadSchedulerNumThreads before reset = (%d, %v), want (1, nil)", n, err)
	}
	if err := lib.ResetThreadScheduler(true); err != nil {
		t.Fatalf("ResetThreadScheduler: %v", err)
	}
	if b.resetSchedulerCalls != 1 || b.resetSchedulerBlocking != 1 {
		t.Fatalf("resetScheduler = (%d, %d), want (1, 1)", b.resetSchedulerCalls, b.resetSchedulerBlocking)
	}
	if n, err := lib.ThreadSchedulerNumThreads(); err != nil || n != 0 {
		t.Fatalf("ThreadSchedulerNumThreads after reset = (%d, %v), want (0, nil)", n, err)
	}
}

func TestModelMockDiagnosticsRaysAndMultiObjective(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel(WithIISStrategy(IISStrategyFromLPRowPriority))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 1)
	y, _ := m.AddContinuousVar(0, 10, 2)
	_, _ = m.AddGE(5, Term{Var: x, Coeff: 1})
	_, _ = m.AddLE(2, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 0})
	st := b.models[m.handle]

	if st.intOpts["iis_strategy"] != abi.IisStrategyFromLpRowPriority {
		t.Fatalf("iis_strategy = %d, want %d", st.intOpts["iis_strategy"], abi.IisStrategyFromLpRowPriority)
	}

	// IIS mapping.
	st.iisColIdx = []abi.HighsInt{0}
	st.iisColBound = []abi.HighsInt{abi.IisBoundLower}
	st.iisRowIdx = []abi.HighsInt{0, 1}
	st.iisRowBound = []abi.HighsInt{abi.IisBoundLower, abi.IisBoundUpper}
	st.iisColStatus = []abi.HighsInt{abi.IisStatusInConflict, abi.IisStatusNotInConflict}
	st.iisRowStatus = []abi.HighsInt{abi.IisStatusInConflict, abi.IisStatusInConflict}

	iis, err := m.IIS()
	if err != nil {
		t.Fatalf("IIS: %v", err)
	}
	if iis.IsEmpty() || len(iis.Vars) != 1 || iis.Vars[0].Bound != IISBoundLower || len(iis.Constraints) != 2 || iis.VarStatuses[1] != IISStatusNotInConflict {
		t.Fatalf("unexpected IIS result: %+v", iis)
	}

	// FeasibilityRelaxation validation & call.
	if _, err := m.FeasibilityRelaxation(nil, FeasibilityRelaxationSpec{}); !errors.Is(err, ErrInvalidInput) { //nolint:staticcheck
		t.Fatalf("nil ctx err = %v, want ErrInvalidInput", err)
	}
	if _, err := m.FeasibilityRelaxation(context.Background(), FeasibilityRelaxationSpec{GlobalRHSPenalty: math.NaN()}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN penalty err = %v, want ErrInvalidInput", err)
	}
	if _, err := m.FeasibilityRelaxation(context.Background(), FeasibilityRelaxationSpec{LocalLowerPenalties: []float64{1}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad local penalty len err = %v, want ErrInvalidInput", err)
	}
	st.colValues = []float64{2, 0}
	st.rowValues = []float64{2, 2}
	sol, err := m.FeasibilityRelaxation(context.Background(), FeasibilityRelaxationSpec{
		GlobalLowerPenalty: -1,
		GlobalUpperPenalty: -1,
		GlobalRHSPenalty:   1,
	})
	if err != nil || !sol.IsOptimal() || st.feasRelaxCalls != 1 {
		t.Fatalf("FeasibilityRelaxation = (%+v, %v), calls=%d", sol, err, st.feasRelaxCalls)
	}

	// Rays (absent then present).
	if ray, ok, err := m.PrimalRay(); err != nil || ok || ray != nil {
		t.Fatalf("absent PrimalRay = (%v, %v, %v)", ray, ok, err)
	}
	st.hasPrimalRay = true
	st.primalRay = []float64{1, 0}
	if ray, ok, err := m.PrimalRay(); err != nil || !ok || len(ray) != 2 || ray[0] != 1 {
		t.Fatalf("present PrimalRay = (%v, %v, %v)", ray, ok, err)
	}
	st.hasDualRay = true
	st.dualRay = []float64{1, -1}
	if ray, ok, err := m.DualRay(); err != nil || !ok || len(ray) != 2 || ray[1] != -1 {
		t.Fatalf("present DualRay = (%v, %v, %v)", ray, ok, err)
	}
	st.hasDualUnbDir = true
	st.dualUnbDir = []float64{0.5, -0.5}
	if dir, ok, err := m.DualUnboundednessDirection(); err != nil || !ok || len(dir) != 2 || dir[0] != 0.5 {
		t.Fatalf("present DualUnboundednessDirection = (%v, %v, %v)", dir, ok, err)
	}

	// Multi-objective validation and row-major packing.
	if err := m.AddLinearObjective(LinearObjective{Weight: 0, Coeffs: []float64{1, 2}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("zero weight err = %v, want ErrInvalidInput", err)
	}
	if err := m.AddLinearObjective(LinearObjective{Weight: 1, Coeffs: []float64{1}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad coeffs len err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetLinearObjectives(
		LinearObjective{Weight: -1, Offset: 0, Coeffs: []float64{10, 20}, AbsTolerance: 0.5, RelTolerance: 0.01, Priority: 2},
		LinearObjective{Weight: 1, Offset: 1, Coeffs: []float64{3, 4}, AbsTolerance: 0, RelTolerance: 0, Priority: 1},
	); err != nil {
		t.Fatalf("SetLinearObjectives: %v", err)
	}
	if len(st.linearObjs) != 2 || st.linearObjs[0].Coeffs[1] != 20 || st.linearObjs[1].Coeffs[0] != 3 || st.linearObjs[0].Priority != 2 {
		t.Fatalf("unexpected linearObjs: %+v", st.linearObjs)
	}
	if err := m.ClearLinearObjectives(); err != nil {
		t.Fatalf("ClearLinearObjectives: %v", err)
	}
	if len(st.linearObjs) != 0 {
		t.Fatalf("expected linearObjs cleared, got %d", len(st.linearObjs))
	}
}

func TestModelMockUserCallbacksAndPanicRecovery(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 1)
	y, _ := m.AddContinuousVar(0, 10, 2)

	// Validation.
	if err := m.SetCallback(nil, CallbackLogging); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil fn err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetCallback(func(CallbackEvent, *CallbackAction) {}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no types err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetCallback(func(CallbackEvent, *CallbackAction) {}, CallbackTypeUnknown); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid type err = %v, want ErrInvalidInput", err)
	}

	// Verify extractCallbackEvent & CallbackAction scoping.
	var (
		runTime = 1.25
		mipNode = int64(42)
		mipGap  = 0.05
		mipSol  = []float64{3.0, 4.0}
	)
	items := map[string]unsafe.Pointer{
		abi.CallbackDataOutRunningTime:  unsafe.Pointer(&runTime),
		abi.CallbackDataOutMipNodeCount: unsafe.Pointer(&mipNode),
		abi.CallbackDataOutMipGap:       unsafe.Pointer(&mipGap),
		abi.CallbackDataOutMipSolution:  unsafe.Pointer(&mipSol[0]),
	}
	ev := extractCallbackEvent(b.api, abi.CallbackMipImprovingSolution, "new incumbent", unsafe.Pointer(&items), 2)
	if ev.Type != CallbackMipImprovingSolution || ev.Message != "new incumbent" || ev.RunningTime != 1.25 || ev.MIPNodeCount != 42 || ev.MIPGap != 0.05 {
		t.Fatalf("unexpected extracted CallbackEvent: %+v", ev)
	}
	if len(ev.MIPSolution) != 2 || ev.MIPSolution[0] != 3.0 || ev.MIPSolution[1] != 4.0 {
		t.Fatalf("unexpected MIPSolution copy: %v", ev.MIPSolution)
	}

	dataIn := &abi.CallbackDataIn{}
	act := &CallbackAction{active: true, api: b.api, dataIn: dataIn, numCol: 2}
	if err := act.SetSolution([]float64{1, 2}); err != nil {
		t.Fatalf("action.SetSolution: %v", err)
	}
	if err := act.SetSparseSolution(VarValue{Var: x, Value: 1}, VarValue{Var: y, Value: 2}); err != nil {
		t.Fatalf("action.SetSparseSolution: %v", err)
	}
	if err := act.RepairSolution(); err != nil {
		t.Fatalf("action.RepairSolution: %v", err)
	}
	act.Interrupt()
	if dataIn.UserInterrupt != 1 {
		t.Fatalf("UserInterrupt = %d, want 1", dataIn.UserInterrupt)
	}
	act.invalidate()
	if err := act.SetSolution([]float64{1, 2}); !errors.Is(err, ErrClosed) {
		t.Fatalf("post-invalidate SetSolution err = %v, want ErrClosed", err)
	}
	if err := act.RepairSolution(); !errors.Is(err, ErrClosed) {
		t.Fatalf("post-invalidate RepairSolution err = %v, want ErrClosed", err)
	}

	// ClearCallback succeeds cleanly.
	if err := m.SetCallback(func(CallbackEvent, *CallbackAction) {}, CallbackLogging); err != nil {
		t.Fatalf("SetCallback: %v", err)
	}
	if err := m.ClearCallback(); err != nil {
		t.Fatalf("ClearCallback: %v", err)
	}
}

type mockDiagOracle struct {
	diag float64
}

func (o mockDiagOracle) Product(x []float64) ([]float64, error) {
	out := make([]float64, len(x))
	for i, v := range x {
		out[i] = o.diag * v
	}
	return out, nil
}

func TestModelMockP2AdvancedOptionsOracleAndLinExpr(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	if lib.GitHash() != "ae2dc9ee9" {
		t.Fatalf("GitHash = %q, want ae2dc9ee9", lib.GitHash())
	}

	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddIntVar(0, 10, 1)
	y, _ := m.AddContinuousVar(0, 10, 2)
	// LinExpr test: 2*x - y + 3 <= 8 -> 2*x - y <= 5.
	expr := NewExpr().Add(2, x).Sub(1, y).AddConst(3)
	c, err := m.AddExprLE(expr, 8)
	if err != nil {
		t.Fatalf("AddExprLE: %v", err)
	}
	st := b.models[m.handle]
	if len(st.rows) != 1 || st.rows[0].upper != 5.0 {
		t.Fatalf("AddExprLE shifted upper = %v, want 5.0", st.rows[0].upper)
	}

	// Option introspection & reset.
	if n, err := m.NumOptions(); err != nil || n != 42 {
		t.Fatalf("NumOptions = (%d, %v), want (42, nil)", n, err)
	}
	if ot, err := m.OptionType("time_limit"); err != nil || ot != OptionTypeDouble {
		t.Fatalf("OptionType(time_limit) = (%v, %v)", ot, err)
	}
	if bv, err := m.BoolOptionValues("output_flag"); err != nil || bv.Current || !bv.Default {
		t.Fatalf("BoolOptionValues = (%+v, %v)", bv, err)
	}
	if iv, err := m.IntOptionValues("threads"); err != nil || iv.Max != 64 {
		t.Fatalf("IntOptionValues = (%+v, %v)", iv, err)
	}
	if dv, err := m.DoubleOptionValues("time_limit"); err != nil || dv.Current != 10 {
		t.Fatalf("DoubleOptionValues = (%+v, %v)", dv, err)
	}
	if sv, err := m.StringOptionValues("presolve"); err != nil || sv.Current != "on" || sv.Default != "choose" {
		t.Fatalf("StringOptionValues = (%+v, %v)", sv, err)
	}
	if err := m.ResetOptions(); err != nil || st.resetOptCount != 1 {
		t.Fatalf("ResetOptions = (%v, count=%d)", err, st.resetOptCount)
	}

	// Ranging, Presolve/Postsolve/Crossover, Scaling, Readback, Basis algebra.
	rng, err := m.Ranging()
	if err != nil || rng.ColCostUp.Value[0] != 5.0 || rng.RowBoundUp.Value[0] != 10.0 {
		t.Fatalf("Ranging = (%+v, %v)", rng, err)
	}
	if err := m.Presolve(); err != nil || st.presolveCount != 1 {
		t.Fatalf("Presolve = (%v, %d)", err, st.presolveCount)
	}
	if err := m.Postsolve([]float64{1, 2}, nil, nil); err != nil || st.postsolveCount != 1 {
		t.Fatalf("Postsolve = (%v, %d)", err, st.postsolveCount)
	}
	if err := m.Crossover([]float64{1, 2}, nil, nil); err != nil || st.crossoverCount != 1 {
		t.Fatalf("Crossover = (%v, %d)", err, st.crossoverCount)
	}
	if err := m.ScaleVar(x, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ScaleVar(0) err = %v, want ErrInvalidInput", err)
	}
	if err := m.ScaleVar(x, 2); err != nil || st.scaleColCalls != 1 {
		t.Fatalf("ScaleVar = (%v, %d)", err, st.scaleColCalls)
	}
	if err := m.ScaleConstraint(c, 3); err != nil || st.scaleRowCalls != 1 {
		t.Fatalf("ScaleConstraint = (%v, %d)", err, st.scaleRowCalls)
	}
	if s, err := m.ObjectiveSense(); err != nil || s != Minimize {
		t.Fatalf("ObjectiveSense = (%v, %v)", s, err)
	}
	if vt, err := m.VarType(x); err != nil || vt != Integer {
		t.Fatalf("VarType = (%v, %v)", vt, err)
	}
	if spec, err := m.Model(MatrixFormatColwise); err != nil || len(spec.ColCosts) != 2 {
		t.Fatalf("Model readback = (%+v, %v)", spec, err)
	}
	if spec, err := m.LP(MatrixFormatRowwise); err != nil || len(spec.ColCosts) != 2 {
		t.Fatalf("LP readback = (%+v, %v)", spec, err)
	}
	if spec, err := m.PresolvedLP(MatrixFormatColwise); err != nil || len(spec.ColCosts) != 2 {
		t.Fatalf("PresolvedLP readback = (%+v, %v)", spec, err)
	}
	if name, err := m.PresolvedVarName(0); err != nil || name != "pcol0" {
		t.Fatalf("PresolvedVarName = (%q, %v)", name, err)
	}
	if name, err := m.PresolvedConstraintName(0); err != nil || name != "prow0" {
		t.Fatalf("PresolvedConstraintName = (%q, %v)", name, err)
	}
	if spec, err := m.FixedLP(MatrixFormatColwise); err != nil || len(spec.ColCosts) != 2 {
		t.Fatalf("FixedLP readback = (%+v, %v)", spec, err)
	}
	if bv, err := m.BasicVariables(); err != nil || len(bv) != 1 {
		t.Fatalf("BasicVariables = (%v, %v)", bv, err)
	}
	if sv, err := m.BasisInverseRow(0); err != nil || sv.Values[0] != 1.0 {
		t.Fatalf("BasisInverseRow = (%+v, %v)", sv, err)
	}
	if sv, err := m.BasisInverseCol(0); err != nil || sv.Values[0] != 1.0 {
		t.Fatalf("BasisInverseCol = (%+v, %v)", sv, err)
	}
	if sv, err := m.BasisSolve([]float64{7}); err != nil || sv.Values[0] != 7.0 {
		t.Fatalf("BasisSolve = (%+v, %v)", sv, err)
	}
	if sv, err := m.BasisTransposeSolve([]float64{9}); err != nil || sv.Values[0] != 9.0 {
		t.Fatalf("BasisTransposeSolve = (%+v, %v)", sv, err)
	}
	if sv, err := m.ReducedRow(0); err != nil || sv.Values[0] != 2.0 {
		t.Fatalf("ReducedRow = (%+v, %v)", sv, err)
	}
	if sv, err := m.ReducedColumn(0); err != nil || sv.Values[0] != 3.0 {
		t.Fatalf("ReducedColumn = (%+v, %v)", sv, err)
	}

	// Hessian oracle validation & lifecycle.
	if err := m.PassHessianOracle(0, mockDiagOracle{2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("dim=0 err = %v, want ErrInvalidInput", err)
	}
	if err := m.PassHessianOracle(2, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil oracle err = %v, want ErrInvalidInput", err)
	}
	if err := m.PassHessianOracle(2, mockDiagOracle{2}); err != nil || st.oracleDim != 2 || st.oracleToken == 0 {
		t.Fatalf("PassHessianOracle = (%v, dim=%d, tok=%d)", err, st.oracleDim, st.oracleToken)
	}
	if err := m.CheckHessianOracle(); err != nil || st.checkOracleCount != 1 {
		t.Fatalf("CheckHessianOracle = (%v, %d)", err, st.checkOracleCount)
	}
}

func TestModelMockP3Utilities(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 2)
	y, _ := m.AddContinuousVar(1, 20, 3)
	z, _ := m.AddContinuousVar(2, 30, 4)
	c0, _ := m.AddGE(4, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 2})
	c1, _ := m.AddLE(8, Term{Var: y, Coeff: 3}, Term{Var: z, Coeff: 4})
	st := b.models[m.handle]

	// IISLP (empty then populated).
	emptySpec, err := m.IISLP(MatrixFormatColwise)
	if err != nil || len(emptySpec.ColCosts) != 0 || len(emptySpec.RowLowers) != 0 {
		t.Fatalf("empty IISLP = (%+v, %v)", emptySpec, err)
	}
	st.iisColIdx = []abi.HighsInt{0}
	st.iisRowIdx = []abi.HighsInt{0}
	iisSpec, err := m.IISLP(MatrixFormatRowwise)
	if err != nil || len(iisSpec.ColCosts) != 1 || len(iisSpec.RowLowers) != 1 || iisSpec.A.Format != MatrixFormatRowwise {
		t.Fatalf("populated IISLP = (%+v, %v)", iisSpec, err)
	}
	if _, err := m.IISLP(MatrixFormatUnknown); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("IISLP invalid format err = %v, want ErrInvalidInput", err)
	}

	// VarsByRange & VarsBySet (including unsorted + duplicate).
	vr, err := m.VarsByRange(x, y)
	if err != nil || len(vr.Vars) != 2 || vr.Costs[0] != 2 || vr.Costs[1] != 3 || len(vr.A.Values) != 3 {
		t.Fatalf("VarsByRange = (%+v, %v)", vr, err)
	}
	vs, err := m.VarsBySet(z, x, z)
	if err != nil || len(vs.Vars) != 2 || vs.Vars[0] != x || vs.Vars[1] != z || vs.Costs[1] != 4 {
		t.Fatalf("VarsBySet = (%+v, %v)", vs, err)
	}
	if _, err := m.VarsByRange(y, x); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("VarsByRange invalid range err = %v, want ErrInvalidInput", err)
	}

	// ConstraintsByRange & ConstraintsBySet.
	cr, err := m.ConstraintsByRange(c0, c1)
	if err != nil || len(cr.Constraints) != 2 || cr.Lowers[0] != 4 || cr.Uppers[1] != 8 || len(cr.A.Values) != 4 {
		t.Fatalf("ConstraintsByRange = (%+v, %v)", cr, err)
	}
	cs, err := m.ConstraintsBySet(c1, c0, c1)
	if err != nil || len(cs.Constraints) != 2 || cs.Constraints[0] != c0 || cs.Constraints[1] != c1 {
		t.Fatalf("ConstraintsBySet = (%+v, %v)", cs, err)
	}
	if _, err := m.ConstraintsByRange(c1, c0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ConstraintsByRange invalid range err = %v, want ErrInvalidInput", err)
	}

	// Generic info introspection.
	if it, err := m.InfoType("simplex_iteration_count"); err != nil || it != InfoTypeInt {
		t.Fatalf("InfoType(int) = (%v, %v)", it, err)
	}
	if it, err := m.InfoType("mip_node_count"); err != nil || it != InfoTypeInt64 {
		t.Fatalf("InfoType(int64) = (%v, %v)", it, err)
	}
	if it, err := m.InfoType("mip_gap"); err != nil || it != InfoTypeDouble {
		t.Fatalf("InfoType(double) = (%v, %v)", it, err)
	}
	if _, err := m.InfoType(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("InfoType('') err = %v, want ErrInvalidInput", err)
	}
	if v, err := m.InfoInt("simplex_iteration_count"); err != nil || v != 5 {
		t.Fatalf("InfoInt = (%d, %v)", v, err)
	}
	if v, err := m.InfoInt64("mip_node_count"); err != nil || v != 3 {
		t.Fatalf("InfoInt64 = (%d, %v)", v, err)
	}
	if _, err := m.InfoFloat("mip_gap"); err != nil {
		t.Fatalf("InfoFloat = %v", err)
	}

	// EnsureColwise / EnsureRowwise.
	if err := m.EnsureColwise(); err != nil || st.ensureColwiseCount != 1 {
		t.Fatalf("EnsureColwise = (%v, %d)", err, st.ensureColwiseCount)
	}
	if err := m.EnsureRowwise(); err != nil || st.ensureRowwiseCount != 1 {
		t.Fatalf("EnsureRowwise = (%v, %d)", err, st.ensureRowwiseCount)
	}

	// SetOptionValue across all 4 types + parse errors.
	if err := m.SetOptionValue("output_flag", "true"); err != nil || st.boolOpts["output_flag"] != 1 {
		t.Fatalf("SetOptionValue(bool) = (%v, %d)", err, st.boolOpts["output_flag"])
	}
	if err := m.SetOptionValue("threads", "4"); err != nil || st.intOpts["threads"] != 4 {
		t.Fatalf("SetOptionValue(int) = (%v, %d)", err, st.intOpts["threads"])
	}
	if err := m.SetOptionValue("time_limit", "12.5"); err != nil || st.doubleOpts["time_limit"] != 12.5 {
		t.Fatalf("SetOptionValue(double) = (%v, %v)", err, st.doubleOpts["time_limit"])
	}
	if err := m.SetOptionValue("presolve", "off"); err != nil || st.strOpts["presolve"] != "off" {
		t.Fatalf("SetOptionValue(string) = (%v, %q)", err, st.strOpts["presolve"])
	}
	if err := m.SetOptionValue("threads", "notanint"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SetOptionValue(bad int) = %v, want ErrInvalidInput", err)
	}

	// CallbackPdlpInterrupt enum & registration.
	if CallbackPdlpInterrupt.String() != "PdlpInterrupt" {
		t.Fatalf("CallbackPdlpInterrupt.String() = %q", CallbackPdlpInterrupt.String())
	}
	if err := m.SetCallback(func(CallbackEvent, *CallbackAction) {}, CallbackPdlpInterrupt); err != nil {
		t.Fatalf("SetCallback(CallbackPdlpInterrupt): %v", err)
	}
	_ = m.ClearCallback()
}

func TestModelMockCutPoolAndQuadExpr(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 0)
	y, _ := m.AddContinuousVar(0, 10, 0)
	z, _ := m.AddContinuousVar(0, 10, 0)

	// 1. CutPool extraction, Cut(i), defensive copying, and forbidInterrupt guard.
	if CallbackMipGetCutPool.String() != "MipGetCutPool" {
		t.Fatalf("CallbackMipGetCutPool.String() = %q", CallbackMipGetCutPool.String())
	}
	var (
		cpNumCol = abi.HighsInt(3)
		cpNumCut = abi.HighsInt(2)
		cpNumNz  = abi.HighsInt(3)
		cpStart  = []abi.HighsInt{0, 2, 3}
		cpIndex  = []abi.HighsInt{0, 1, 2}
		cpValue  = []float64{1.5, -2.0, 4.0}
		cpLower  = []float64{-math.Inf(1), 1.0}
		cpUpper  = []float64{5.0, math.Inf(1)}
	)
	items := map[string]unsafe.Pointer{
		abi.CallbackDataOutCutpoolNumCol: unsafe.Pointer(&cpNumCol),
		abi.CallbackDataOutCutpoolNumCut: unsafe.Pointer(&cpNumCut),
		abi.CallbackDataOutCutpoolNumNz:  unsafe.Pointer(&cpNumNz),
		abi.CallbackDataOutCutpoolStart:  unsafe.Pointer(&cpStart[0]),
		abi.CallbackDataOutCutpoolIndex:  unsafe.Pointer(&cpIndex[0]),
		abi.CallbackDataOutCutpoolValue:  unsafe.Pointer(&cpValue[0]),
		abi.CallbackDataOutCutpoolLower:  unsafe.Pointer(&cpLower[0]),
		abi.CallbackDataOutCutpoolUpper:  unsafe.Pointer(&cpUpper[0]),
	}
	ev := extractCallbackEvent(b.api, abi.CallbackMipGetCutPool, "MIP cut pool", unsafe.Pointer(&items), 3)
	// Mutate backing slices to prove ev.CutPool holds independent Go-owned copies.
	cpValue[0] = 999
	cpUpper[0] = -999
	if ev.Type != CallbackMipGetCutPool || ev.CutPool == nil || ev.CutPool.NumCols != 3 || ev.CutPool.NumCuts != 2 {
		t.Fatalf("unexpected CutPool event: %+v", ev)
	}
	terms0, lo0, hi0, ok := ev.CutPool.Cut(0)
	if !ok || len(terms0) != 2 || terms0[0].Var != x || terms0[0].Coeff != 1.5 || terms0[1].Var != y || terms0[1].Coeff != -2.0 || !math.IsInf(lo0, -1) || hi0 != 5.0 {
		t.Fatalf("Cut(0) = (%+v, %v, %v, %v)", terms0, lo0, hi0, ok)
	}
	terms1, lo1, hi1, ok := ev.CutPool.Cut(1)
	if !ok || len(terms1) != 1 || terms1[0].Var != z || terms1[0].Coeff != 4.0 || lo1 != 1.0 || !math.IsInf(hi1, 1) {
		t.Fatalf("Cut(1) = (%+v, %v, %v, %v)", terms1, lo1, hi1, ok)
	}
	if _, _, _, ok := ev.CutPool.Cut(2); ok {
		t.Fatal("Cut(2) should return ok=false")
	}
	dataIn := &abi.CallbackDataIn{}
	cutAct := &CallbackAction{active: true, forbidInterrupt: true, api: b.api, dataIn: dataIn, numCol: 3}
	cutAct.Interrupt()
	if dataIn.UserInterrupt != 0 {
		t.Fatalf("UserInterrupt on CallbackMipGetCutPool = %d, want 0", dataIn.UserInterrupt)
	}

	// 2. QuadExpr algebra, symmetry folding, cancellation, AddSquaredLinExpr, and HessianSpec.
	q := NewQuadExpr().
		AddSquare(1.0, x).  // +1*x^2 -> Q[0,0] += 2
		AddQuad(2.0, x, y). // +2*x*y -> Q[1,0] += 2
		AddQuad(1.0, y, x). // +1*y*x -> Q[1,0] += 1 (total 3)
		AddSquare(2.0, y).  // +2*y^2 -> Q[1,1] += 4
		AddQuad(5.0, x, z). // +5*x*z
		SubQuad(5.0, z, x). // -5*z*x -> cancels to 0
		Sub(4.0, x).
		Sub(6.0, y).
		AddConst(7.0)
	h, err := q.HessianSpec(3)
	if err != nil {
		t.Fatalf("HessianSpec: %v", err)
	}
	if h.Dim != 3 || h.Format != HessianFormatTriangular || len(h.Starts) != 3 || len(h.Indices) != 3 {
		t.Fatalf("unexpected HessianSpec: %+v", h)
	}
	// Column 0: (0,0)=2, (1,0)=3; Column 1: (1,1)=4; Column 2: empty.
	if h.Starts[0] != 0 || h.Starts[1] != 2 || h.Starts[2] != 3 ||
		h.Indices[0] != 0 || h.Values[0] != 2 ||
		h.Indices[1] != 1 || h.Values[1] != 3 ||
		h.Indices[2] != 1 || h.Values[2] != 4 {
		t.Fatalf("unexpected CSC Hessian entries: %+v", h)
	}

	// AddSquaredLinExpr: 0.5 * (x - 2*y + 3)^2 = 0.5*x^2 - 2*x*y + 2*y^2 + 3*x - 6*y + 4.5
	sq := NewQuadExpr().AddSquaredLinExpr(0.5, NewExpr().Add(1, x).Sub(2, y).AddConst(3))
	sqH, err := sq.HessianSpec(3)
	if err != nil {
		t.Fatalf("sq HessianSpec: %v", err)
	}
	// Q[0,0]=1, Q[1,0]=-2, Q[1,1]=4, const=4.5
	if sq.Const() != 4.5 || len(sqH.Values) != 3 || sqH.Values[0] != 1 || sqH.Values[1] != -2 || sqH.Values[2] != 4 {
		t.Fatalf("unexpected AddSquaredLinExpr result: const=%v H=%+v", sq.Const(), sqH)
	}

	// SetQuadObjective & SetExprObjective.
	st := b.models[m.handle]
	if err := m.SetQuadObjective(q, Minimize); err != nil {
		t.Fatalf("SetQuadObjective: %v", err)
	}
	if st.sense != abi.ObjSenseMinimize || st.offset != 7.0 || st.cols[0].cost != -4 || st.cols[1].cost != -6 || st.cols[2].cost != 0 || st.hessianDim != 3 || st.hessianNz != 3 {
		t.Fatalf("unexpected model state after SetQuadObjective: sense=%d offset=%v costs=[%v,%v,%v] hessian=(%d,%d)",
			st.sense, st.offset, st.cols[0].cost, st.cols[1].cost, st.cols[2].cost, st.hessianDim, st.hessianNz)
	}
	if err := m.SetExprObjective(NewExpr().Add(3, x).AddConst(2), Maximize); err != nil {
		t.Fatalf("SetExprObjective: %v", err)
	}
	if st.sense != abi.ObjSenseMaximize || st.offset != 2.0 || st.cols[0].cost != 3 || st.cols[1].cost != 0 || st.hessianDim != 0 || st.hessianNz != 0 {
		t.Fatalf("unexpected model state after SetExprObjective: sense=%d offset=%v costs=[%v,%v] hessian=(%d,%d)",
			st.sense, st.offset, st.cols[0].cost, st.cols[1].cost, st.hessianDim, st.hessianNz)
	}

	// Validation errors must fail closed.
	if err := m.SetQuadObjective(NewQuadExpr().AddSquare(math.NaN(), x), Minimize); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NaN quad coeff err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetQuadObjective(NewQuadExpr().AddQuad(1, x, Var(99)), Minimize); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out-of-range var err = %v, want ErrInvalidInput", err)
	}
	if err := m.SetQuadObjective(q, SenseUnknown); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid sense err = %v, want ErrInvalidInput", err)
	}
}

func TestModelMockBasisFileIO(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")
	m, err := lib.NewModel()
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	defer m.Close()

	x, _ := m.AddContinuousVar(0, 10, 2)
	y, _ := m.AddContinuousVar(0, 10, 3)
	c0, _ := m.AddGE(4, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 1})
	c1, _ := m.AddGE(6, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 2})
	_ = m.SetVarName(x, "oats")
	_ = m.SetVarName(y, "milk")
	_ = m.SetConstraintName(c0, "cal")
	_ = m.SetConstraintName(c1, "pro")

	st := b.models[m.handle]
	st.basisCol = []abi.HighsInt{abi.BasisStatusBasic, abi.BasisStatusLower}
	st.basisRow = []abi.HighsInt{abi.BasisStatusUpper, abi.BasisStatusBasic}

	// WriteBasisTo produces official HiGHS_basis_file v2 format.
	var buf bytes.Buffer
	if err := m.WriteBasisTo(&buf); err != nil {
		t.Fatalf("WriteBasisTo: %v", err)
	}
	want := "HiGHS_basis_file v2\nValid\n# Columns 2\noats 1\nmilk 0\n# Rows 2\ncal 2\npro 1\n"
	if buf.String() != want {
		t.Fatalf("WriteBasisTo =\n%q\nwant:\n%q", buf.String(), want)
	}

	// ReadBasisFrom maps by name even when order in file is reversed.
	reordered := "HiGHS_basis_file v2\nValid\n# Columns 2\nmilk 2\noats 0\n# Rows 2\npro 0\ncal 1\n"
	if err := m.ReadBasisFrom(strings.NewReader(reordered)); err != nil {
		t.Fatalf("ReadBasisFrom reordered: %v", err)
	}
	if st.basisCol[0] != abi.BasisStatusLower || st.basisCol[1] != abi.BasisStatusUpper ||
		st.basisRow[0] != abi.BasisStatusBasic || st.basisRow[1] != abi.BasisStatusLower {
		t.Fatalf("basis after reordered ReadBasisFrom = cols:%v rows:%v", st.basisCol, st.basisRow)
	}

	// WriteBasis / ReadBasis round-trip on disk.
	basPath := filepath.Join(t.TempDir(), "test.bas")
	if err := m.WriteBasis(basPath); err != nil {
		t.Fatalf("WriteBasis: %v", err)
	}
	st.basisCol = []abi.HighsInt{0, 0}
	st.basisRow = []abi.HighsInt{0, 0}
	if err := m.ReadBasis(basPath); err != nil {
		t.Fatalf("ReadBasis: %v", err)
	}
	if st.basisCol[1] != abi.BasisStatusUpper || st.basisRow[0] != abi.BasisStatusBasic {
		t.Fatalf("basis after disk round-trip = cols:%v rows:%v", st.basisCol, st.basisRow)
	}

	// Unnamed model uses C0/R0 fallback and positional reading.
	m2, _ := lib.NewModel()
	defer m2.Close()
	u, _ := m2.AddContinuousVar(0, 10, 1)
	_, _ = m2.AddLE(5, Term{Var: u, Coeff: 1})
	st2 := b.models[m2.handle]
	st2.basisCol = []abi.HighsInt{abi.BasisStatusBasic}
	st2.basisRow = []abi.HighsInt{abi.BasisStatusUpper}
	var buf2 bytes.Buffer
	if err := m2.WriteBasisTo(&buf2); err != nil {
		t.Fatalf("unnamed WriteBasisTo: %v", err)
	}
	if !strings.Contains(buf2.String(), "C0 1\n") || !strings.Contains(buf2.String(), "R0 2\n") {
		t.Fatalf("unexpected unnamed basis output:\n%s", buf2.String())
	}
	if err := m2.ReadBasisFrom(strings.NewReader(buf2.String())); err != nil {
		t.Fatalf("unnamed ReadBasisFrom: %v", err)
	}

	// Validation & failure modes.
	if err := m.WriteBasisTo(nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil writer err = %v", err)
	}
	if err := m.ReadBasisFrom(nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil reader err = %v", err)
	}
	for name, bad := range map[string]string{
		"deprecated_v1": "HiGHS_basis_file v1\nValid\n# Columns 2\n1 0\n# Rows 2\n2 1\n",
		"none_status":   "HiGHS_basis_file v2\nNone\n",
		"wrong_cols":    "HiGHS_basis_file v2\nValid\n# Columns 1\noats 1\n# Rows 2\ncal 2\npro 1\n",
		"bad_status":    "HiGHS_basis_file v2\nValid\n# Columns 2\noats 9\nmilk 0\n# Rows 2\ncal 2\npro 1\n",
		"unknown_name":  "HiGHS_basis_file v2\nValid\n# Columns 2\noats 1\nunknown 0\n# Rows 2\ncal 2\npro 1\n",
		"dup_name":      "HiGHS_basis_file v2\nValid\n# Columns 2\noats 1\noats 0\n# Rows 2\ncal 2\npro 1\n",
	} {
		if err := m.ReadBasisFrom(strings.NewReader(bad)); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ReadBasisFrom(%s) err = %v, want ErrInvalidInput", name, err)
		}
	}

	// WriteBasis with no valid basis must fail without creating file.
	st.getBasisRC = abi.StatusError
	noFile := filepath.Join(t.TempDir(), "should_not_exist.bas")
	if err := m.WriteBasis(noFile); !errors.Is(err, ErrNativeCall) {
		t.Fatalf("WriteBasis without valid basis err = %v, want ErrNativeCall", err)
	}
	if _, err := os.Stat(noFile); !os.IsNotExist(err) {
		t.Fatalf("expected %q not to be created on GetBasis failure", noFile)
	}
}

func TestModelMockMIPSolutionPool(t *testing.T) {
	b := newFakeBackend()
	lib := newLibraryFromAPI(b.api, "/fake/libhighs.dylib")

	// Validation on options & runtime setter.
	if _, err := lib.NewModel(WithMIPSolutionPool(MIPSolutionPoolMode(99), 0)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid mode err = %v, want ErrInvalidInput", err)
	}
	if _, err := lib.NewModel(WithMIPSolutionPool(MIPSolutionPoolImproving, -1)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative cap err = %v, want ErrInvalidInput", err)
	}

	m, err := lib.NewModel(WithMIPSolutionPool(MIPSolutionPoolImproving, 2))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	x, _ := m.AddBinaryVar(1)
	y, _ := m.AddBinaryVar(2)
	_, _ = m.AddLE(2, Term{Var: x, Coeff: 1}, Term{Var: y, Coeff: 1})

	// Coexisting user callback subscribed only to CallbackLogging must NOT be called
	// for internal CallbackMipImprovingSolution events.
	var userCalls int
	if err := m.SetCallback(func(ev CallbackEvent, _ *CallbackAction) {
		userCalls++
	}, CallbackLogging); err != nil {
		t.Fatalf("SetCallback: %v", err)
	}

	// Simulate HiGHS firing 3 improving incumbent callbacks inside Run via the
	// registered callback token (testing cap=2 retention + deep copy isolation).
	st := b.models[m.handle]
	if err := m.SetMIPSolutionPool(MIPSolutionPoolImproving, 2); err != nil {
		t.Fatalf("SetMIPSolutionPool: %v", err)
	}
	st.onRun = func(s *fakeModelState) {
		if !s.startedCBs[abi.CallbackMipImprovingSolution] {
			t.Errorf("expected CallbackMipImprovingSolution to be started")
		}
		if s.callbackData == 0 {
			t.Errorf("expected non-zero callback token")
		}
	}
	if _, err := m.Solve(context.Background()); err != nil {
		t.Fatalf("Solve: %v", err)
	}
	if userCalls != 0 {
		t.Fatalf("userCalls = %d, want 0 (no spurious user callbacks)", userCalls)
	}

	// Directly verify ring-cap & defensive deep copy via SavedMIPSolutions.
	m.mu.Lock()
	m.savedMIPSolutions = []SavedMIPSolution{
		{Objective: 10, ColValues: []float64{1, 0}},
		{Objective: 15, ColValues: []float64{1, 1}},
	}
	m.mu.Unlock()
	pool, err := m.SavedMIPSolutions()
	if err != nil || len(pool) != 2 || pool[0].Value(x) != 1 || pool[1].Value(y) != 1 || pool[1].Value(Var(99)) != 0 {
		t.Fatalf("SavedMIPSolutions = (%+v, %v)", pool, err)
	}
	pool[0].ColValues[0] = 999
	pool2, _ := m.SavedMIPSolutions()
	if pool2[0].Value(x) != 1 {
		t.Fatalf("mutating returned slice mutated internal pool: got %v", pool2[0].Value(x))
	}

	// ClearSolver clears saved MIP solutions.
	if err := m.ClearSolver(); err != nil {
		t.Fatalf("ClearSolver: %v", err)
	}
	if empty, err := m.SavedMIPSolutions(); err != nil || len(empty) != 0 {
		t.Fatalf("after ClearSolver SavedMIPSolutions = (%+v, %v), want empty", empty, err)
	}

	// Close returns ErrClosed on SavedMIPSolutions & SetMIPSolutionPool.
	_ = m.Close()
	if _, err := m.SavedMIPSolutions(); !errors.Is(err, ErrClosed) {
		t.Fatalf("SavedMIPSolutions after Close err = %v, want ErrClosed", err)
	}
	if err := m.SetMIPSolutionPool(MIPSolutionPoolOff, 0); !errors.Is(err, ErrClosed) {
		t.Fatalf("SetMIPSolutionPool after Close err = %v, want ErrClosed", err)
	}
}
