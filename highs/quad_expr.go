package highs

import (
	"cmp"
	"fmt"
	"math"
	"runtime"
	"slices"

	"github.com/bububa/highsgo/internal/abi"
)

// QuadTerm represents one quadratic term (Coeff * Var1 * Var2) inside a QuadExpr.
type QuadTerm struct {
	Var1  Var
	Var2  Var
	Coeff float64
}

// QuadExpr is a lightweight, zero-dependency pure-Go builder for quadratic
// expressions of the form:
//
//	sum(q_k * var1_k * var2_k) + sum(c_i * var_i) + constant
//
// QuadExpr uses natural algebraic coefficients: AddSquare(a, x) (or
// AddQuad(a, x, x)) represents a*x^2 (contributing 2*a to Q[x,x] in HiGHS's
// 0.5 * x^T Q x Hessian form), and AddQuad(b, x, y) for x != y represents
// b*x*y (contributing b to Q[max(x,y), min(x,y)]).
//
// The zero value of QuadExpr is a valid empty expression (0).
type QuadExpr struct {
	quadTerms []QuadTerm
	linTerms  []Term
	constant  float64
}

// NewQuadExpr creates an empty QuadExpr.
func NewQuadExpr() *QuadExpr {
	return &QuadExpr{}
}

// AddQuad appends coeff * v1 * v2 to the quadratic expression and returns q for chaining.
func (q *QuadExpr) AddQuad(coeff float64, v1, v2 Var) *QuadExpr {
	q.quadTerms = append(q.quadTerms, QuadTerm{Var1: v1, Var2: v2, Coeff: coeff})
	return q
}

// SubQuad appends (-coeff) * v1 * v2 to the quadratic expression and returns q for chaining.
func (q *QuadExpr) SubQuad(coeff float64, v1, v2 Var) *QuadExpr {
	q.quadTerms = append(q.quadTerms, QuadTerm{Var1: v1, Var2: v2, Coeff: -coeff})
	return q
}

// AddSquare appends coeff * v^2 to the quadratic expression and returns q for chaining.
func (q *QuadExpr) AddSquare(coeff float64, v Var) *QuadExpr {
	return q.AddQuad(coeff, v, v)
}

// Add appends linear term coeff * v to the expression and returns q for chaining.
func (q *QuadExpr) Add(coeff float64, v Var) *QuadExpr {
	q.linTerms = append(q.linTerms, Term{Var: v, Coeff: coeff})
	return q
}

// Sub appends linear term (-coeff) * v to the expression and returns q for chaining.
func (q *QuadExpr) Sub(coeff float64, v Var) *QuadExpr {
	q.linTerms = append(q.linTerms, Term{Var: v, Coeff: -coeff})
	return q
}

// AddVar appends linear term 1.0 * v to the expression and returns q for chaining.
func (q *QuadExpr) AddVar(v Var) *QuadExpr {
	q.linTerms = append(q.linTerms, Term{Var: v, Coeff: 1})
	return q
}

// AddTerm appends linear term t to the expression and returns q for chaining.
func (q *QuadExpr) AddTerm(t Term) *QuadExpr {
	q.linTerms = append(q.linTerms, t)
	return q
}

// AddConst adds constant offset c to the expression and returns q for chaining.
func (q *QuadExpr) AddConst(c float64) *QuadExpr {
	q.constant += c
	return q
}

// AddLinExpr appends all linear terms and the constant from lin into q.
func (q *QuadExpr) AddLinExpr(lin *LinExpr) *QuadExpr {
	if lin == nil {
		return q
	}
	q.linTerms = append(q.linTerms, lin.terms...)
	q.constant += lin.constant
	return q
}

// AddQuadExpr appends all quadratic terms, linear terms, and the constant from other into q.
func (q *QuadExpr) AddQuadExpr(other *QuadExpr) *QuadExpr {
	if other == nil {
		return q
	}
	q.quadTerms = append(q.quadTerms, other.quadTerms...)
	q.linTerms = append(q.linTerms, other.linTerms...)
	q.constant += other.constant
	return q
}

// AddSquaredLinExpr expands weight * (lin)^2 into quadratic, linear, and
// constant terms and appends them to q. This is convenient for least-squares
// objectives, L2 regularization, and tracking-error penalties.
func (q *QuadExpr) AddSquaredLinExpr(weight float64, lin *LinExpr) *QuadExpr {
	if lin == nil {
		return q
	}
	c := lin.constant
	if term := weight * c * c; term != 0 {
		q.constant += term
	}
	if len(lin.terms) == 0 {
		return q
	}

	// Merge duplicate variables in lin deterministically before squaring.
	merged := make(map[Var]float64, len(lin.terms))
	vars := make([]Var, 0, len(lin.terms))
	for _, t := range lin.terms {
		if _, exists := merged[t.Var]; !exists {
			vars = append(vars, t.Var)
		}
		merged[t.Var] += t.Coeff
	}
	slices.Sort(vars)

	for i, vi := range vars {
		ai := merged[vi]
		if ai == 0 {
			continue
		}
		if diag := weight * ai * ai; diag != 0 {
			q.quadTerms = append(q.quadTerms, QuadTerm{Var1: vi, Var2: vi, Coeff: diag})
		}
		if linCoeff := 2 * weight * c * ai; linCoeff != 0 {
			q.linTerms = append(q.linTerms, Term{Var: vi, Coeff: linCoeff})
		}
		for j := i + 1; j < len(vars); j++ {
			vj := vars[j]
			aj := merged[vj]
			if aj == 0 {
				continue
			}
			if cross := 2 * weight * ai * aj; cross != 0 {
				q.quadTerms = append(q.quadTerms, QuadTerm{Var1: vi, Var2: vj, Coeff: cross})
			}
		}
	}
	return q
}

// Scale multiplies all quadratic terms, linear terms, and the constant in q by factor in place.
func (q *QuadExpr) Scale(factor float64) *QuadExpr {
	for i := range q.quadTerms {
		q.quadTerms[i].Coeff *= factor
	}
	for i := range q.linTerms {
		q.linTerms[i].Coeff *= factor
	}
	q.constant *= factor
	return q
}

// QuadTerms returns a defensive copy of q's quadratic terms.
func (q *QuadExpr) QuadTerms() []QuadTerm {
	if q == nil || len(q.quadTerms) == 0 {
		return nil
	}
	return append([]QuadTerm(nil), q.quadTerms...)
}

// LinTerms returns a defensive copy of q's linear terms.
func (q *QuadExpr) LinTerms() []Term {
	if q == nil || len(q.linTerms) == 0 {
		return nil
	}
	return append([]Term(nil), q.linTerms...)
}

// Const returns q's constant offset.
func (q *QuadExpr) Const() float64 {
	if q == nil {
		return 0
	}
	return q.constant
}

// Clone returns an independent copy of q.
func (q *QuadExpr) Clone() *QuadExpr {
	if q == nil {
		return &QuadExpr{}
	}
	return &QuadExpr{
		quadTerms: q.QuadTerms(),
		linTerms:  q.LinTerms(),
		constant:  q.constant,
	}
}

type hessianEntry struct {
	col int32
	row int32
	val float64
}

// HessianSpec compiles the quadratic terms of q into HiGHS's lower-triangular
// CSC HessianSpec (for 0.5 * x^T Q x) with dimension dim.
//
// Diagonal terms a*x_i^2 contribute 2*a to Q[i,i]; off-diagonal pairs b*x_i*x_j
// (and symmetric b'*x_j*x_i) fold into Q[max(i,j), min(i,j)]. Exact-zero
// cancelled entries are omitted. If no nonzero quadratic terms remain, returns
// an empty HessianSpec{Dim: 0, Format: HessianFormatTriangular}.
func (q *QuadExpr) HessianSpec(dim int) (HessianSpec, error) {
	if dim < 0 || dim > math.MaxInt32 {
		return HessianSpec{}, fmt.Errorf("%w: invalid Hessian dim %d", ErrInvalidInput, dim)
	}
	if q == nil || len(q.quadTerms) == 0 {
		return HessianSpec{Dim: 0, Format: HessianFormatTriangular}, nil
	}

	accum := make(map[[2]int32]float64, len(q.quadTerms))
	for i, qt := range q.quadTerms {
		if err := validateFinite(qt.Coeff, fmt.Sprintf("quadTerms[%d].Coeff", i)); err != nil {
			return HessianSpec{}, err
		}
		if qt.Var1 < 0 || int(qt.Var1) >= dim {
			return HessianSpec{}, fmt.Errorf("%w: quadTerms[%d].Var1 index %d out of range [0, %d)", ErrInvalidInput, i, qt.Var1, dim)
		}
		if qt.Var2 < 0 || int(qt.Var2) >= dim {
			return HessianSpec{}, fmt.Errorf("%w: quadTerms[%d].Var2 index %d out of range [0, %d)", ErrInvalidInput, i, qt.Var2, dim)
		}
		col, row := int32(qt.Var1), int32(qt.Var2)
		if col > row {
			col, row = row, col
		}
		if col == row {
			accum[[2]int32{col, row}] += 2 * qt.Coeff
		} else {
			accum[[2]int32{col, row}] += qt.Coeff
		}
	}

	entries := make([]hessianEntry, 0, len(accum))
	for k, v := range accum {
		if err := validateFinite(v, fmt.Sprintf("Q[%d,%d]", k[1], k[0])); err != nil {
			return HessianSpec{}, err
		}
		if v == 0 {
			continue
		}
		entries = append(entries, hessianEntry{col: k[0], row: k[1], val: v})
	}
	if len(entries) == 0 {
		return HessianSpec{Dim: 0, Format: HessianFormatTriangular}, nil
	}
	if len(entries) > math.MaxInt32 {
		return HessianSpec{}, fmt.Errorf("%w: too many Hessian nonzeros (%d)", ErrInvalidInput, len(entries))
	}

	slices.SortFunc(entries, func(a, b hessianEntry) int {
		if c := cmp.Compare(a.col, b.col); c != 0 {
			return c
		}
		return cmp.Compare(a.row, b.row)
	})

	starts := make([]int32, dim)
	indices := make([]int32, len(entries))
	values := make([]float64, len(entries))
	curCol := int32(0)
	for i, e := range entries {
		for curCol <= e.col {
			starts[curCol] = int32(i)
			curCol++
		}
		indices[i] = e.row
		values[i] = e.val
	}
	for int(curCol) < dim {
		starts[curCol] = int32(len(entries))
		curCol++
	}

	return HessianSpec{
		Dim:     dim,
		Format:  HessianFormatTriangular,
		Starts:  starts,
		Indices: indices,
		Values:  values,
	}, nil
}

// SetQuadObjective replaces the model's entire objective (sense, constant
// offset, all variable linear costs, and quadratic Hessian) with expr.
//
// Variables not referenced in expr have their linear cost reset to 0. If expr
// has no nonzero quadratic terms, any previously passed Hessian or Hessian
// oracle is cleared.
func (m *Model) SetQuadObjective(expr *QuadExpr, sense Sense) error {
	abiSense, ok := sense.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid sense %v", ErrInvalidInput, sense)
	}
	var offset float64
	if expr != nil {
		offset = expr.constant
		if err := validateFinite(offset, "expr.Const"); err != nil {
			return err
		}
		for i, t := range expr.linTerms {
			if err := validateFinite(t.Coeff, fmt.Sprintf("linTerms[%d].Coeff", i)); err != nil {
				return err
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	costs := make([]float64, numCol)
	if expr != nil {
		for i, t := range expr.linTerms {
			if t.Var < 0 || int(t.Var) >= numCol {
				return fmt.Errorf("%w: linTerms[%d].Var index %d out of range [0, %d)", ErrInvalidInput, i, t.Var, numCol)
			}
			costs[t.Var] += t.Coeff
		}
		for i, c := range costs {
			if err := validateFinite(c, fmt.Sprintf("cost[%d]", i)); err != nil {
				return err
			}
		}
	}

	hessian, err := expr.HessianSpec(numCol)
	if err != nil {
		return err
	}

	if rc := m.api.ChangeObjectiveSense(m.handle, abiSense); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeObjectiveSense failed", ErrNativeCall)
	}
	if rc := m.api.ChangeObjectiveOffset(m.handle, offset); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_changeObjectiveOffset failed", ErrNativeCall)
	}
	if numCol > 0 {
		set := make([]abi.HighsInt, numCol)
		for i := 0; i < numCol; i++ {
			set[i] = abi.HighsInt(i)
		}
		rc := m.api.ChangeColsCostBySet(m.handle, abi.HighsInt(numCol), &set[0], &costs[0])
		runtime.KeepAlive(set)
		runtime.KeepAlive(costs)
		if rc == abi.StatusError {
			return fmt.Errorf("%w: Highs_changeColsCostBySet failed", ErrNativeCall)
		}
	}

	rc := m.api.PassHessian(
		m.handle,
		abi.HighsInt(hessian.Dim),
		abi.HighsInt(len(hessian.Values)),
		abi.HessianFormatTriangular,
		int32SlicePtr(hessian.Starts),
		int32SlicePtr(hessian.Indices),
		float64SlicePtr(hessian.Values),
	)
	runtime.KeepAlive(hessian.Starts)
	runtime.KeepAlive(hessian.Indices)
	runtime.KeepAlive(hessian.Values)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_passHessian failed", ErrNativeCall)
	}
	m.clearHessianOracleLocked()
	return nil
}

// SetExprObjective replaces the model's entire objective (sense, constant
// offset, and all variable linear costs) with the linear expression expr,
// clearing any previously attached quadratic Hessian or Hessian oracle.
func (m *Model) SetExprObjective(expr *LinExpr, sense Sense) error {
	if expr == nil {
		return m.SetQuadObjective(nil, sense)
	}
	q := &QuadExpr{
		linTerms: expr.terms,
		constant: expr.constant,
	}
	return m.SetQuadObjective(q, sense)
}
