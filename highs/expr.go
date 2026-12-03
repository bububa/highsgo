package highs

import "fmt"

// LinExpr is a lightweight, zero-dependency pure-Go builder for linear
// expressions of the form: sum(coeff_i * var_i) + constant.
//
// The zero value of LinExpr is a valid empty expression (0).
type LinExpr struct {
	terms    []Term
	constant float64
}

// NewExpr creates a LinExpr initialized with optional terms.
func NewExpr(terms ...Term) *LinExpr {
	e := &LinExpr{}
	if len(terms) > 0 {
		e.terms = append([]Term(nil), terms...)
	}
	return e
}

// Add appends coeff * v to the expression and returns e for chaining.
func (e *LinExpr) Add(coeff float64, v Var) *LinExpr {
	e.terms = append(e.terms, Term{Var: v, Coeff: coeff})
	return e
}

// Sub appends (-coeff) * v to the expression and returns e for chaining.
func (e *LinExpr) Sub(coeff float64, v Var) *LinExpr {
	e.terms = append(e.terms, Term{Var: v, Coeff: -coeff})
	return e
}

// AddVar appends 1.0 * v to the expression and returns e for chaining.
func (e *LinExpr) AddVar(v Var) *LinExpr {
	e.terms = append(e.terms, Term{Var: v, Coeff: 1})
	return e
}

// AddTerm appends t to the expression and returns e for chaining.
func (e *LinExpr) AddTerm(t Term) *LinExpr {
	e.terms = append(e.terms, t)
	return e
}

// AddConst adds a constant offset c to the expression and returns e for chaining.
func (e *LinExpr) AddConst(c float64) *LinExpr {
	e.constant += c
	return e
}

// AddExpr appends all terms and the constant from other into e.
func (e *LinExpr) AddExpr(other *LinExpr) *LinExpr {
	if other == nil {
		return e
	}
	e.terms = append(e.terms, other.terms...)
	e.constant += other.constant
	return e
}

// Scale multiplies all terms and the constant in e by factor in place.
func (e *LinExpr) Scale(factor float64) *LinExpr {
	for i := range e.terms {
		e.terms[i].Coeff *= factor
	}
	e.constant *= factor
	return e
}

// Terms returns a defensive copy of the expression's linear terms.
func (e *LinExpr) Terms() []Term {
	if e == nil || len(e.terms) == 0 {
		return nil
	}
	return append([]Term(nil), e.terms...)
}

// Const returns the expression's constant offset.
func (e *LinExpr) Const() float64 {
	if e == nil {
		return 0
	}
	return e.constant
}

// Clone returns an independent copy of e.
func (e *LinExpr) Clone() *LinExpr {
	if e == nil {
		return &LinExpr{}
	}
	return &LinExpr{
		terms:    e.Terms(),
		constant: e.constant,
	}
}

// AddExprConstraint adds the ranged constraint: lower <= expr <= upper.
// Any constant term in expr is subtracted from finite bounds automatically.
func (m *Model) AddExprConstraint(expr *LinExpr, lower, upper float64) (Constraint, error) {
	if expr == nil {
		return m.AddConstraint(lower, upper)
	}
	if err := validateFinite(expr.constant, "expr.Const"); err != nil {
		return 0, err
	}
	return m.AddConstraint(lower-expr.constant, upper-expr.constant, expr.terms...)
}

// AddExprEQ adds the equality constraint: expr == rhs.
func (m *Model) AddExprEQ(expr *LinExpr, rhs float64) (Constraint, error) {
	if err := validateFinite(rhs, "rhs"); err != nil {
		return 0, err
	}
	if expr == nil {
		return m.AddEQ(rhs)
	}
	if err := validateFinite(expr.constant, "expr.Const"); err != nil {
		return 0, fmt.Errorf("%w", err)
	}
	return m.AddEQ(rhs-expr.constant, expr.terms...)
}

// AddExprLE adds the inequality constraint: expr <= rhs.
func (m *Model) AddExprLE(expr *LinExpr, rhs float64) (Constraint, error) {
	if err := validateFinite(rhs, "rhs"); err != nil {
		return 0, err
	}
	if expr == nil {
		return m.AddLE(rhs)
	}
	if err := validateFinite(expr.constant, "expr.Const"); err != nil {
		return 0, err
	}
	return m.AddLE(rhs-expr.constant, expr.terms...)
}

// AddExprGE adds the inequality constraint: expr >= lhs.
func (m *Model) AddExprGE(expr *LinExpr, lhs float64) (Constraint, error) {
	if err := validateFinite(lhs, "lhs"); err != nil {
		return 0, err
	}
	if expr == nil {
		return m.AddGE(lhs)
	}
	if err := validateFinite(expr.constant, "expr.Const"); err != nil {
		return 0, err
	}
	return m.AddGE(lhs-expr.constant, expr.terms...)
}
