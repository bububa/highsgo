package highs

import (
	"fmt"
	"math"
)

type standardFormColKind uint8

const (
	sfColShiftLower standardFormColKind = iota
	sfColShiftUpper
	sfColFree
)

type standardFormColMap struct {
	kind   standardFormColKind
	shift  float64
	negCol int
}

// StandardFormLP holds an LP converted to canonical standard form:
//
//	minimize    Offset + Cost^T x_sf
//	subject to  A * x_sf = RHS
//	            x_sf >= 0
//
// Column and row ordering match HiGHS C++ Highs::getStandardFormLp (v1.16.1):
//   - Columns [0, OrigNumCol): original variables (shifted or negated in place).
//   - Next columns: upper-bound slacks for boxed/fixed original variables.
//   - Next columns: negative split parts (x_j^-) for free variables.
//   - Final columns: row slack (+1 for <=) and surplus (-1 for >=) variables.
//
// A is stored in Compressed Sparse Column (CSC) format (MatrixFormatColwise)
// using the same SparseMatrix convention as ModelSpec (len(A.Starts) == NumCol).
//
// When OriginalSense is Maximize, the standard-form problem minimizes the
// negated objective; use OriginalObjective to map optimal values back to the
// original sense, and RecoverColValues to map a standard-form primal vector
// back to original decision variable values.
type StandardFormLP struct {
	OriginalSense Sense
	OrigNumCol    int
	OrigNumRow    int

	NumCol int
	NumRow int
	Offset float64
	Cost   []float64
	RHS    []float64
	A      SparseMatrix

	colMaps []standardFormColMap
}

// NumNz returns the number of non-zero entries in the standard-form constraint matrix A.
func (sf *StandardFormLP) NumNz() int {
	if sf == nil {
		return 0
	}
	return len(sf.A.Values)
}

// OriginalObjective converts a standard-form objective value back to the
// original model's optimization sense.
func (sf *StandardFormLP) OriginalObjective(sfObjective float64) float64 {
	if sf != nil && sf.OriginalSense == Maximize {
		return negateFloat(sfObjective)
	}
	return sfObjective
}

// RecoverColValues maps a standard-form primal solution vector (length NumCol)
// back to the original decision variable values (length OrigNumCol).
func (sf *StandardFormLP) RecoverColValues(sfColValues []float64) ([]float64, error) {
	if sf == nil {
		return nil, fmt.Errorf("%w: nil StandardFormLP", ErrInvalidInput)
	}
	if len(sfColValues) != sf.NumCol {
		return nil, fmt.Errorf("%w: sfColValues length (%d) must equal StandardFormLP.NumCol (%d)",
			ErrInvalidInput, len(sfColValues), sf.NumCol)
	}
	if len(sf.colMaps) != sf.OrigNumCol {
		return nil, fmt.Errorf("%w: StandardFormLP is missing variable recovery metadata", ErrInvalidInput)
	}
	for i, v := range sfColValues {
		if err := validateFinite(v, fmt.Sprintf("sfColValues[%d]", i)); err != nil {
			return nil, err
		}
	}

	orig := make([]float64, sf.OrigNumCol)
	for j, cm := range sf.colMaps {
		switch cm.kind {
		case sfColShiftLower:
			orig[j] = cm.shift + sfColValues[j]
		case sfColShiftUpper:
			orig[j] = cm.shift - sfColValues[j]
		case sfColFree:
			orig[j] = sfColValues[j] - sfColValues[cm.negCol]
		}
	}
	return orig, nil
}

// ToModelSpec returns a Go-owned deep-copied ModelSpec representing this
// standard-form LP (Sense=Minimize, ColLowers=0, ColUppers=+Inf,
// RowLowers=RowUppers=RHS, CSC A), ready to pass directly to Model.PassModel.
func (sf *StandardFormLP) ToModelSpec() ModelSpec {
	if sf == nil {
		return ModelSpec{
			Sense: Minimize,
			A:     SparseMatrix{Format: MatrixFormatColwise},
		}
	}
	colLowers := make([]float64, sf.NumCol)
	colUppers := make([]float64, sf.NumCol)
	posInf := math.Inf(1)
	for i := range colUppers {
		colUppers[i] = posInf
	}
	return ModelSpec{
		Sense:     Minimize,
		Offset:    sf.Offset,
		ColCosts:  append([]float64(nil), sf.Cost...),
		ColLowers: colLowers,
		ColUppers: colUppers,
		RowLowers: append([]float64(nil), sf.RHS...),
		RowUppers: append([]float64(nil), sf.RHS...),
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  append([]int32(nil), sf.A.Starts...),
			Indices: append([]int32(nil), sf.A.Indices...),
			Values:  append([]float64(nil), sf.A.Values...),
		},
	}
}

// StandardFormLP converts the incumbent LP of m into canonical standard form
// (matching HiGHS C++ Highs::getStandardFormLp).
//
// Like Highs::getStandardFormLp, this operates on the linear LP portion of the
// model (ignoring any integrality constraints or quadratic Hessian).
func (m *Model) StandardFormLP() (*StandardFormLP, error) {
	spec, err := m.LP(MatrixFormatColwise)
	if err != nil {
		return nil, err
	}
	return standardFormLP(spec, m.inf)
}

// StandardFormLP converts s into canonical standard form (matching HiGHS C++
// Highs::getStandardFormLp).
//
// Both MatrixFormatColwise (or MatrixFormatUnknown, defaulting to Colwise) and
// MatrixFormatRowwise input matrices are supported. Like Highs::getStandardFormLp,
// any Integrality or Hessian fields on s are ignored (LP relaxation).
func (s *ModelSpec) StandardFormLP() (*StandardFormLP, error) {
	return standardFormLP(s, math.Inf(1))
}

type sfRowMapping struct {
	count int
	r0    int
	r1    int
}

type sfSlack struct {
	row   int
	coeff float64
}

func standardFormLP(spec *ModelSpec, inf float64) (*StandardFormLP, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil ModelSpec", ErrInvalidInput)
	}

	var sense float64
	switch spec.Sense {
	case Minimize:
		sense = 1
	case Maximize:
		sense = -1
	default:
		return nil, fmt.Errorf("%w: invalid Sense %v", ErrInvalidInput, spec.Sense)
	}

	if err := validateFinite(spec.Offset, "Offset"); err != nil {
		return nil, err
	}

	origNumCol := len(spec.ColCosts)
	origNumRow := len(spec.RowLowers)
	if len(spec.ColLowers) != origNumCol || len(spec.ColUppers) != origNumCol {
		return nil, fmt.Errorf("%w: ColCosts (%d), ColLowers (%d), and ColUppers (%d) must have equal length",
			ErrInvalidInput, origNumCol, len(spec.ColLowers), len(spec.ColUppers))
	}
	if len(spec.RowUppers) != origNumRow {
		return nil, fmt.Errorf("%w: RowLowers (%d) and RowUppers (%d) must have equal length",
			ErrInvalidInput, origNumRow, len(spec.RowUppers))
	}
	if origNumCol > math.MaxInt32 || origNumRow > math.MaxInt32 {
		return nil, fmt.Errorf("%w: model dimensions exceed int32 limits", ErrInvalidInput)
	}

	for i, c := range spec.ColCosts {
		if err := validateFinite(c, fmt.Sprintf("ColCosts[%d]", i)); err != nil {
			return nil, err
		}
	}

	aFmt := spec.A.Format
	if aFmt == MatrixFormatUnknown {
		aFmt = MatrixFormatColwise
	}
	if aFmt != MatrixFormatColwise && aFmt != MatrixFormatRowwise {
		return nil, fmt.Errorf("%w: invalid MatrixFormat %v", ErrInvalidInput, spec.A.Format)
	}
	if len(spec.A.Indices) != len(spec.A.Values) {
		return nil, fmt.Errorf("%w: A.Indices (%d) != A.Values (%d)",
			ErrInvalidInput, len(spec.A.Indices), len(spec.A.Values))
	}
	if len(spec.A.Values) > math.MaxInt32 {
		return nil, fmt.Errorf("%w: too many constraint nonzeros (%d)", ErrInvalidInput, len(spec.A.Values))
	}
	if len(spec.A.Values) > 0 {
		expectedStarts := origNumCol
		maxIdx := origNumRow
		if aFmt == MatrixFormatRowwise {
			expectedStarts = origNumRow
			maxIdx = origNumCol
		}
		if len(spec.A.Starts) != expectedStarts {
			return nil, fmt.Errorf("%w: A.Starts length (%d) must equal %d",
				ErrInvalidInput, len(spec.A.Starts), expectedStarts)
		}
		if err := validateSparseMatrix(spec.A.Starts, spec.A.Indices, spec.A.Values, maxIdx, "A"); err != nil {
			return nil, err
		}
	}

	colLowers := make([]float64, origNumCol)
	colUppers := make([]float64, origNumCol)
	for j := 0; j < origNumCol; j++ {
		lo, hi, err := normalizeBounds(spec.ColLowers[j], spec.ColUppers[j], inf)
		if err != nil {
			return nil, fmt.Errorf("col %d: %w", j, err)
		}
		colLowers[j] = lo
		colUppers[j] = hi
	}

	rowLowers := make([]float64, origNumRow)
	rowUppers := make([]float64, origNumRow)
	for r := 0; r < origNumRow; r++ {
		lo, hi, err := normalizeBounds(spec.RowLowers[r], spec.RowUppers[r], inf)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", r, err)
		}
		rowLowers[r] = lo
		rowUppers[r] = hi
	}

	// Step 1: Classify original rows into standard-form rows and record slacks.
	rowMap := make([]sfRowMapping, origNumRow)
	rhs := make([]float64, 0, origNumRow)
	var slacks []sfSlack
	for r := 0; r < origNumRow; r++ {
		lo, hi := rowLowers[r], rowUppers[r]
		switch {
		case lo <= -inf && hi >= inf:
			// Free row: omitted in standard form (matches HiGHS Release behavior).
			rowMap[r] = sfRowMapping{count: 0}
		case lo == hi:
			sfRow := len(rhs)
			rhs = append(rhs, hi)
			rowMap[r] = sfRowMapping{count: 1, r0: sfRow}
		case lo <= -inf:
			sfRow := len(rhs)
			rhs = append(rhs, hi)
			slacks = append(slacks, sfSlack{row: sfRow, coeff: 1})
			rowMap[r] = sfRowMapping{count: 1, r0: sfRow}
		case hi >= inf:
			sfRow := len(rhs)
			rhs = append(rhs, lo)
			slacks = append(slacks, sfSlack{row: sfRow, coeff: -1})
			rowMap[r] = sfRowMapping{count: 1, r0: sfRow}
		default:
			// Boxed (ranged) row: emit lower surplus row then upper slack row.
			rLo := len(rhs)
			rhs = append(rhs, lo)
			slacks = append(slacks, sfSlack{row: rLo, coeff: -1})

			rHi := len(rhs)
			rhs = append(rhs, hi)
			slacks = append(slacks, sfSlack{row: rHi, coeff: 1})

			rowMap[r] = sfRowMapping{count: 2, r0: rLo, r1: rHi}
		}
	}

	// Step 2: Add upper-bound rows for boxed and fixed original columns.
	boxedUBRow := make([]int, origNumCol)
	var boxedUBRows []int
	for j := 0; j < origNumCol; j++ {
		if colLowers[j] > -inf && colUppers[j] < inf {
			ubRow := len(rhs)
			rhs = append(rhs, colUppers[j])
			boxedUBRow[j] = ubRow
			boxedUBRows = append(boxedUBRows, ubRow)
		} else {
			boxedUBRow[j] = -1
		}
	}

	// Step 3: Populate CSC entries for original columns [0, origNumCol).
	colStarts := make([]int, origNumCol, origNumCol+len(boxedUBRows)+len(slacks))
	var sfIndices []int
	var sfValues []float64

	if aFmt == MatrixFormatColwise {
		sfIndices = make([]int, 0, len(spec.A.Values)+len(boxedUBRows)*2+len(slacks))
		sfValues = make([]float64, 0, len(spec.A.Values)+len(boxedUBRows)*2+len(slacks))
		nnzIn := len(spec.A.Values)
		for j := 0; j < origNumCol; j++ {
			colStarts[j] = len(sfValues)
			if nnzIn > 0 {
				s := int(spec.A.Starts[j])
				e := nnzIn
				if j+1 < origNumCol {
					e = int(spec.A.Starts[j+1])
				}
				for k := s; k < e; k++ {
					v := spec.A.Values[k]
					if v == 0 {
						continue
					}
					rm := rowMap[spec.A.Indices[k]]
					if rm.count >= 1 {
						sfIndices = append(sfIndices, rm.r0)
						sfValues = append(sfValues, v)
					}
					if rm.count == 2 {
						sfIndices = append(sfIndices, rm.r1)
						sfValues = append(sfValues, v)
					}
				}
			}
			if boxedUBRow[j] >= 0 {
				sfIndices = append(sfIndices, boxedUBRow[j])
				sfValues = append(sfValues, 1)
			}
		}
	} else {
		colCounts := make([]int, origNumCol)
		nnzIn := len(spec.A.Values)
		if nnzIn > 0 {
			for r := 0; r < origNumRow; r++ {
				rm := rowMap[r]
				if rm.count == 0 {
					continue
				}
				s := int(spec.A.Starts[r])
				e := nnzIn
				if r+1 < origNumRow {
					e = int(spec.A.Starts[r+1])
				}
				for k := s; k < e; k++ {
					if spec.A.Values[k] == 0 {
						continue
					}
					colCounts[spec.A.Indices[k]] += rm.count
				}
			}
		}
		totalOrigNz := 0
		for j := 0; j < origNumCol; j++ {
			if boxedUBRow[j] >= 0 {
				colCounts[j]++
			}
			colStarts[j] = totalOrigNz
			totalOrigNz += colCounts[j]
		}
		sfIndices = make([]int, totalOrigNz, totalOrigNz+len(boxedUBRows)+len(slacks))
		sfValues = make([]float64, totalOrigNz, totalOrigNz+len(boxedUBRows)+len(slacks))
		cursor := append([]int(nil), colStarts...)
		if nnzIn > 0 {
			for r := 0; r < origNumRow; r++ {
				rm := rowMap[r]
				if rm.count == 0 {
					continue
				}
				s := int(spec.A.Starts[r])
				e := nnzIn
				if r+1 < origNumRow {
					e = int(spec.A.Starts[r+1])
				}
				for k := s; k < e; k++ {
					v := spec.A.Values[k]
					if v == 0 {
						continue
					}
					j := int(spec.A.Indices[k])
					if rm.count >= 1 {
						pos := cursor[j]
						sfIndices[pos] = rm.r0
						sfValues[pos] = v
						cursor[j] = pos + 1
					}
					if rm.count == 2 {
						pos := cursor[j]
						sfIndices[pos] = rm.r1
						sfValues[pos] = v
						cursor[j] = pos + 1
					}
				}
			}
		}
		for j := 0; j < origNumCol; j++ {
			if boxedUBRow[j] >= 0 {
				pos := cursor[j]
				sfIndices[pos] = boxedUBRow[j]
				sfValues[pos] = 1
				cursor[j] = pos + 1
			}
		}
	}

	origBlockNz := len(sfValues)

	// Step 4: Append boxed-column upper-bound slack columns (cost 0, entry (ubRow, +1)).
	sfCost := make([]float64, origNumCol, origNumCol+len(boxedUBRows)+len(slacks))
	for _, ubRow := range boxedUBRows {
		sfCost = append(sfCost, 0)
		colStarts = append(colStarts, len(sfValues))
		sfIndices = append(sfIndices, ubRow)
		sfValues = append(sfValues, 1)
	}

	// Step 5: Enforce non-negativity on original columns via shifting, negation, or splitting.
	offset := sense * spec.Offset
	if offset == 0 {
		offset = 0
	}
	colMaps := make([]standardFormColMap, origNumCol)
	for j := 0; j < origNumCol; j++ {
		c := sense * spec.ColCosts[j]
		if c == 0 {
			c = 0
		}
		lo, hi := colLowers[j], colUppers[j]
		start := colStarts[j]
		end := origBlockNz
		if j+1 < origNumCol {
			end = colStarts[j+1]
		}

		switch {
		case lo > -inf:
			// x_j = lo + X_j, X_j >= 0
			sfCost[j] = c
			colMaps[j] = standardFormColMap{kind: sfColShiftLower, shift: lo}
			if lo != 0 {
				offset += c * lo
				for k := start; k < end; k++ {
					rhs[sfIndices[k]] -= sfValues[k] * lo
				}
			}
		case hi < inf:
			// x_j = hi - X_j, X_j >= 0
			sfCost[j] = negateFloat(c)
			colMaps[j] = standardFormColMap{kind: sfColShiftUpper, shift: hi}
			if hi != 0 {
				offset += c * hi
			}
			for k := start; k < end; k++ {
				if hi != 0 {
					rhs[sfIndices[k]] -= sfValues[k] * hi
				}
				sfValues[k] = negateFloat(sfValues[k])
			}
		default:
			// Free variable: x_j = x_j^+ - x_j^-, with x_j^+, x_j^- >= 0
			sfCost[j] = c
			negCol := len(sfCost)
			colMaps[j] = standardFormColMap{kind: sfColFree, negCol: negCol}
			sfCost = append(sfCost, negateFloat(c))
			colStarts = append(colStarts, len(sfValues))
			for k := start; k < end; k++ {
				sfIndices = append(sfIndices, sfIndices[k])
				sfValues = append(sfValues, negateFloat(sfValues[k]))
			}
		}
	}

	// Step 6: Append row slack (+1) and surplus (-1) columns.
	for _, sl := range slacks {
		sfCost = append(sfCost, 0)
		colStarts = append(colStarts, len(sfValues))
		sfIndices = append(sfIndices, sl.row)
		sfValues = append(sfValues, sl.coeff)
	}

	// Step 7: Final dimension and numerical safety checks.
	numCol := len(sfCost)
	numRow := len(rhs)
	numNz := len(sfValues)
	if numCol > math.MaxInt32 || numRow > math.MaxInt32 || numNz > math.MaxInt32 {
		return nil, fmt.Errorf("%w: standard-form LP dimensions exceed int32 limits (cols=%d, rows=%d, nnz=%d)",
			ErrInvalidInput, numCol, numRow, numNz)
	}
	if err := validateFinite(offset, "standard-form Offset"); err != nil {
		return nil, err
	}
	for i, v := range rhs {
		if err := validateFinite(v, fmt.Sprintf("standard-form RHS[%d]", i)); err != nil {
			return nil, err
		}
	}

	starts32 := make([]int32, numCol)
	for i, s := range colStarts {
		starts32[i] = int32(s)
	}
	indices32 := make([]int32, numNz)
	for i, idx := range sfIndices {
		indices32[i] = int32(idx)
	}

	return &StandardFormLP{
		OriginalSense: spec.Sense,
		OrigNumCol:    origNumCol,
		OrigNumRow:    origNumRow,
		NumCol:        numCol,
		NumRow:        numRow,
		Offset:        offset,
		Cost:          sfCost,
		RHS:           rhs,
		A: SparseMatrix{
			Format:  MatrixFormatColwise,
			Starts:  starts32,
			Indices: indices32,
			Values:  sfValues,
		},
		colMaps: colMaps,
	}, nil
}

func negateFloat(v float64) float64 {
	if v == 0 {
		return 0
	}
	return -v
}
