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
}

type fakeBackend struct {
	mu                     sync.Mutex
	nextID                 uintptr
	models                 map[uintptr]*fakeModelState
	verBuf                 []byte
	api                    *abi.API
	resetSchedulerCalls    int
	resetSchedulerBlocking abi.HighsInt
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
	if err := lib.ResetThreadScheduler(true); err != nil {
		t.Fatalf("ResetThreadScheduler: %v", err)
	}
	if b.resetSchedulerCalls != 1 || b.resetSchedulerBlocking != 1 {
		t.Fatalf("resetScheduler = (%d, %d), want (1, 1)", b.resetSchedulerCalls, b.resetSchedulerBlocking)
	}
}
