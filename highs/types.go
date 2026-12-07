package highs

import (
	"fmt"

	"github.com/bububa/highsgo/internal/abi"
)

// noCopy may be embedded into structs which must not be copied after first use.
// Checked by `go vet -copylocks`.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// Sense specifies whether an optimization model minimizes or maximizes its objective.
type Sense int

const (
	SenseUnknown Sense = iota
	Minimize
	Maximize
)

func (s Sense) String() string {
	switch s {
	case Minimize:
		return "Minimize"
	case Maximize:
		return "Maximize"
	default:
		return "Unknown"
	}
}

func (s Sense) toABI() (abi.HighsInt, bool) {
	switch s {
	case Minimize:
		return abi.ObjSenseMinimize, true
	case Maximize:
		return abi.ObjSenseMaximize, true
	default:
		return 0, false
	}
}

func senseFromABI(s abi.HighsInt) Sense {
	switch s {
	case abi.ObjSenseMinimize:
		return Minimize
	case abi.ObjSenseMaximize:
		return Maximize
	default:
		return SenseUnknown
	}
}

// VarType specifies the integrality domain of a decision variable.
// The zero value is Continuous.
type VarType int

const (
	Continuous VarType = iota
	Integer
	SemiContinuous
	SemiInteger
	ImplicitInteger
)

func (v VarType) String() string {
	switch v {
	case Continuous:
		return "Continuous"
	case Integer:
		return "Integer"
	case SemiContinuous:
		return "SemiContinuous"
	case SemiInteger:
		return "SemiInteger"
	case ImplicitInteger:
		return "ImplicitInteger"
	default:
		return fmt.Sprintf("VarType(%d)", int(v))
	}
}

func (v VarType) toABI() (abi.HighsInt, bool) {
	switch v {
	case Continuous:
		return abi.VarTypeContinuous, true
	case Integer:
		return abi.VarTypeInteger, true
	case SemiContinuous:
		return abi.VarTypeSemiContinuous, true
	case SemiInteger:
		return abi.VarTypeSemiInteger, true
	case ImplicitInteger:
		return abi.VarTypeImplicitInteger, true
	default:
		return 0, false
	}
}

func varTypeFromABI(v abi.HighsInt) VarType {
	switch v {
	case abi.VarTypeInteger:
		return Integer
	case abi.VarTypeSemiContinuous:
		return SemiContinuous
	case abi.VarTypeSemiInteger:
		return SemiInteger
	case abi.VarTypeImplicitInteger:
		return ImplicitInteger
	default:
		return Continuous
	}
}

// CallStatus represents the return code of a HiGHS C API invocation.
type CallStatus int

const (
	CallStatusUnknown CallStatus = iota
	CallStatusOK
	CallStatusWarning
	CallStatusError
)

func (c CallStatus) String() string {
	switch c {
	case CallStatusOK:
		return "OK"
	case CallStatusWarning:
		return "Warning"
	case CallStatusError:
		return "Error"
	default:
		return "Unknown"
	}
}

func callStatusFromABI(rc abi.HighsInt) CallStatus {
	switch rc {
	case abi.StatusOK:
		return CallStatusOK
	case abi.StatusWarning:
		return CallStatusWarning
	case abi.StatusError:
		return CallStatusError
	default:
		return CallStatusUnknown
	}
}

// ModelStatus represents HiGHS's termination status for a solved model.
type ModelStatus int

const (
	ModelStatusNotSet ModelStatus = iota
	ModelStatusLoadError
	ModelStatusModelError
	ModelStatusPresolveError
	ModelStatusSolveError
	ModelStatusPostsolveError
	ModelStatusModelEmpty
	ModelStatusOptimal
	ModelStatusInfeasible
	ModelStatusUnboundedOrInfeasible
	ModelStatusUnbounded
	ModelStatusObjectiveBound
	ModelStatusObjectiveTarget
	ModelStatusTimeLimit
	ModelStatusIterationLimit
	ModelStatusUnknown
	ModelStatusSolutionLimit
	ModelStatusInterrupt
	ModelStatusMemoryLimit
	ModelStatusHighsInterrupt
)

func (s ModelStatus) String() string {
	switch s {
	case ModelStatusNotSet:
		return "NotSet"
	case ModelStatusLoadError:
		return "LoadError"
	case ModelStatusModelError:
		return "ModelError"
	case ModelStatusPresolveError:
		return "PresolveError"
	case ModelStatusSolveError:
		return "SolveError"
	case ModelStatusPostsolveError:
		return "PostsolveError"
	case ModelStatusModelEmpty:
		return "ModelEmpty"
	case ModelStatusOptimal:
		return "Optimal"
	case ModelStatusInfeasible:
		return "Infeasible"
	case ModelStatusUnboundedOrInfeasible:
		return "UnboundedOrInfeasible"
	case ModelStatusUnbounded:
		return "Unbounded"
	case ModelStatusObjectiveBound:
		return "ObjectiveBound"
	case ModelStatusObjectiveTarget:
		return "ObjectiveTarget"
	case ModelStatusTimeLimit:
		return "TimeLimit"
	case ModelStatusIterationLimit:
		return "IterationLimit"
	case ModelStatusUnknown:
		return "Unknown"
	case ModelStatusSolutionLimit:
		return "SolutionLimit"
	case ModelStatusInterrupt:
		return "Interrupt"
	case ModelStatusMemoryLimit:
		return "MemoryLimit"
	case ModelStatusHighsInterrupt:
		return "HighsInterrupt"
	default:
		return fmt.Sprintf("ModelStatus(%d)", int(s))
	}
}

func modelStatusFromABI(st abi.HighsInt) ModelStatus {
	switch st {
	case abi.ModelStatusNotset:
		return ModelStatusNotSet
	case abi.ModelStatusLoadError:
		return ModelStatusLoadError
	case abi.ModelStatusModelError:
		return ModelStatusModelError
	case abi.ModelStatusPresolveError:
		return ModelStatusPresolveError
	case abi.ModelStatusSolveError:
		return ModelStatusSolveError
	case abi.ModelStatusPostsolveError:
		return ModelStatusPostsolveError
	case abi.ModelStatusModelEmpty:
		return ModelStatusModelEmpty
	case abi.ModelStatusOptimal:
		return ModelStatusOptimal
	case abi.ModelStatusInfeasible:
		return ModelStatusInfeasible
	case abi.ModelStatusUnboundedOrInfeasible:
		return ModelStatusUnboundedOrInfeasible
	case abi.ModelStatusUnbounded:
		return ModelStatusUnbounded
	case abi.ModelStatusObjectiveBound:
		return ModelStatusObjectiveBound
	case abi.ModelStatusObjectiveTarget:
		return ModelStatusObjectiveTarget
	case abi.ModelStatusTimeLimit:
		return ModelStatusTimeLimit
	case abi.ModelStatusIterationLimit:
		return ModelStatusIterationLimit
	case abi.ModelStatusUnknown:
		return ModelStatusUnknown
	case abi.ModelStatusSolutionLimit:
		return ModelStatusSolutionLimit
	case abi.ModelStatusInterrupt:
		return ModelStatusInterrupt
	case abi.ModelStatusMemoryLimit:
		return ModelStatusMemoryLimit
	case abi.ModelStatusHighsInterrupt:
		return ModelStatusHighsInterrupt
	default:
		return ModelStatusUnknown
	}
}

// SolutionStatus indicates whether a primal or dual solution is absent, infeasible, or feasible.
type SolutionStatus int

const (
	SolutionStatusNone SolutionStatus = iota
	SolutionStatusInfeasible
	SolutionStatusFeasible
)

func (s SolutionStatus) String() string {
	switch s {
	case SolutionStatusNone:
		return "None"
	case SolutionStatusInfeasible:
		return "Infeasible"
	case SolutionStatusFeasible:
		return "Feasible"
	default:
		return fmt.Sprintf("SolutionStatus(%d)", int(s))
	}
}

func solutionStatusFromABI(st abi.HighsInt) SolutionStatus {
	switch st {
	case abi.SolutionStatusInfeasible:
		return SolutionStatusInfeasible
	case abi.SolutionStatusFeasible:
		return SolutionStatusFeasible
	default:
		return SolutionStatusNone
	}
}

// MatrixFormat selects compressed sparse column (CSC) or compressed sparse row (CSR) layout.
type MatrixFormat int

const (
	MatrixFormatUnknown MatrixFormat = iota
	MatrixFormatColwise
	MatrixFormatRowwise
)

func (f MatrixFormat) toABI() (abi.HighsInt, bool) {
	switch f {
	case MatrixFormatColwise:
		return abi.MatrixFormatColwise, true
	case MatrixFormatRowwise:
		return abi.MatrixFormatRowwise, true
	default:
		return 0, false
	}
}

// HessianFormat selects the sparse storage layout for a quadratic objective Hessian.
type HessianFormat int

const (
	HessianFormatUnknown HessianFormat = iota
	HessianFormatTriangular
	HessianFormatSquare
)

func (f HessianFormat) toABI() (abi.HighsInt, bool) {
	switch f {
	case HessianFormatTriangular:
		return abi.HessianFormatTriangular, true
	case HessianFormatSquare:
		return abi.HessianFormatSquare, true
	default:
		return 0, false
	}
}

// Var identifies a column (decision variable) in a Model.
type Var int32

// Index returns the zero-based column index of the variable.
func (v Var) Index() int { return int(v) }

// Constraint identifies a row (linear constraint) in a Model.
type Constraint int32

// Index returns the zero-based row index of the constraint.
func (c Constraint) Index() int { return int(c) }

// Term represents one linear term (Coeff * Var) inside a constraint.
type Term struct {
	Var   Var
	Coeff float64
}

// BasisStatus represents the simplex basis status of a variable or constraint.
type BasisStatus int

const (
	BasisStatusUnknown BasisStatus = iota
	BasisStatusLower
	BasisStatusBasic
	BasisStatusUpper
	BasisStatusZero
	BasisStatusNonbasic
)

func (b BasisStatus) String() string {
	switch b {
	case BasisStatusLower:
		return "Lower"
	case BasisStatusBasic:
		return "Basic"
	case BasisStatusUpper:
		return "Upper"
	case BasisStatusZero:
		return "Zero"
	case BasisStatusNonbasic:
		return "Nonbasic"
	default:
		return fmt.Sprintf("BasisStatus(%d)", int(b))
	}
}

func (b BasisStatus) toABI() (abi.HighsInt, bool) {
	switch b {
	case BasisStatusLower:
		return abi.BasisStatusLower, true
	case BasisStatusBasic:
		return abi.BasisStatusBasic, true
	case BasisStatusUpper:
		return abi.BasisStatusUpper, true
	case BasisStatusZero:
		return abi.BasisStatusZero, true
	case BasisStatusNonbasic:
		return abi.BasisStatusNonbasic, true
	default:
		return 0, false
	}
}

func basisStatusFromABI(st abi.HighsInt) BasisStatus {
	switch st {
	case abi.BasisStatusLower:
		return BasisStatusLower
	case abi.BasisStatusBasic:
		return BasisStatusBasic
	case abi.BasisStatusUpper:
		return BasisStatusUpper
	case abi.BasisStatusZero:
		return BasisStatusZero
	case abi.BasisStatusNonbasic:
		return BasisStatusNonbasic
	default:
		return BasisStatusUnknown
	}
}

// Basis holds a Go-owned LP simplex basis snapshot.
type Basis struct {
	ColStatus []BasisStatus
	RowStatus []BasisStatus
}

// SolutionInput supplies an initial primal and/or dual solution for warm start.
// Any nil slice is omitted (passed as NULL to HiGHS).
type SolutionInput struct {
	ColValues []float64
	RowValues []float64
	ColDuals  []float64
	RowDuals  []float64
}

// VarValue pairs a variable with an initial primal value for SetSparseSolution.
type VarValue struct {
	Var   Var
	Value float64
}

// ConstraintSpec describes one linear constraint for batch AddConstraints.
type ConstraintSpec struct {
	Lower float64
	Upper float64
	Terms []Term
}

// VarSpec describes a decision variable for AddVarSpec or AddVars.
type VarSpec struct {
	Lower float64
	Upper float64
	Cost  float64
	Type  VarType
}

// SparseMatrix holds a sparse constraint matrix in CSC (MatrixFormatColwise)
// or CSR (MatrixFormatRowwise) form.
//
// Starts has length numCols (for Colwise) or numRows (for Rowwise), matching
// HiGHS's C API convention.
type SparseMatrix struct {
	Format  MatrixFormat
	Starts  []int32
	Indices []int32
	Values  []float64
}

// HessianSpec describes the sparse Hessian matrix Q for the quadratic objective
// term 0.5 * x^T Q x.
//
// For HiGHS, Format should be HessianFormatTriangular with the lower-triangular
// entries stored in CSC format (equivalently upper-triangular in CSR format).
type HessianSpec struct {
	Dim     int
	Format  HessianFormat
	Starts  []int32
	Indices []int32
	Values  []float64
}

// ModelSpec defines an entire LP, MILP, or QP model for batch loading via PassModel.
type ModelSpec struct {
	Sense       Sense
	Offset      float64
	ColCosts    []float64
	ColLowers   []float64
	ColUppers   []float64
	RowLowers   []float64
	RowUppers   []float64
	A           SparseMatrix
	Hessian     *HessianSpec
	Integrality []VarType
}

// SolveInfo holds solver telemetry copied out of HiGHS after a solve.
type SolveInfo struct {
	RuntimeSeconds       float64
	SimplexIterations    int
	IPMIterations        int
	MIPNodeCount         int64
	MIPGap               float64
	MIPDualBound         float64
	PrimalSolutionStatus SolutionStatus
	DualSolutionStatus   SolutionStatus
	BasisValid           bool
}

// Solution holds the Go-owned optimization result returned by Model.Solve.
// It remains completely valid after Model.Close.
type Solution struct {
	Status     ModelStatus
	CallStatus CallStatus
	Objective  float64
	ColValues  []float64
	ColDuals   []float64
	RowValues  []float64
	RowDuals   []float64
	Info       SolveInfo
}

// IsOptimal reports whether the model terminated with ModelStatusOptimal.
func (s *Solution) IsOptimal() bool {
	return s != nil && s.Status == ModelStatusOptimal
}

// HasPrimalSolution reports whether primal variable values were extracted.
func (s *Solution) HasPrimalSolution() bool {
	return s != nil && len(s.ColValues) > 0 && s.Info.PrimalSolutionStatus != SolutionStatusNone
}

// HasDualSolution reports whether dual variable values were extracted.
func (s *Solution) HasDualSolution() bool {
	return s != nil && len(s.ColDuals) > 0 && s.Info.DualSolutionStatus != SolutionStatusNone
}

// Value returns the primal solution value for variable v, or 0 if unavailable
// or out of bounds.
func (s *Solution) Value(v Var) float64 {
	if s == nil || v < 0 || int(v) >= len(s.ColValues) {
		return 0
	}
	return s.ColValues[v]
}

// Dual returns the reduced cost (column dual) for variable v, or 0 if unavailable
// or out of bounds.
func (s *Solution) Dual(v Var) float64 {
	if s == nil || v < 0 || int(v) >= len(s.ColDuals) {
		return 0
	}
	return s.ColDuals[v]
}

// RowValue returns the primal activity of constraint c, or 0 if unavailable or
// out of bounds.
func (s *Solution) RowValue(c Constraint) float64 {
	if s == nil || c < 0 || int(c) >= len(s.RowValues) {
		return 0
	}
	return s.RowValues[c]
}

// RowDual returns the dual value (shadow price) of constraint c, or 0 if
// unavailable or out of bounds.
func (s *Solution) RowDual(c Constraint) float64 {
	if s == nil || c < 0 || int(c) >= len(s.RowDuals) {
		return 0
	}
	return s.RowDuals[c]
}

// IISStrategy selects the algorithm strategy for Model.IIS.
type IISStrategy int

const (
	IISStrategyLight IISStrategy = iota
	IISStrategyFromLPRowPriority
	IISStrategyFromLPColPriority
)

func (s IISStrategy) toABI() (abi.HighsInt, bool) {
	switch s {
	case IISStrategyLight:
		return abi.IisStrategyLight, true
	case IISStrategyFromLPRowPriority:
		return abi.IisStrategyFromLpRowPriority, true
	case IISStrategyFromLPColPriority:
		return abi.IisStrategyFromLpColPriority, true
	default:
		return 0, false
	}
}

// IISBoundStatus indicates which bound of a variable or constraint participates in an IIS.
type IISBoundStatus int

const (
	IISBoundUnknown IISBoundStatus = iota
	IISBoundFree
	IISBoundLower
	IISBoundUpper
	IISBoundBoxed
)

func (b IISBoundStatus) String() string {
	switch b {
	case IISBoundFree:
		return "Free"
	case IISBoundLower:
		return "Lower"
	case IISBoundUpper:
		return "Upper"
	case IISBoundBoxed:
		return "Boxed"
	default:
		return "Unknown"
	}
}

func iisBoundFromABI(v abi.HighsInt) IISBoundStatus {
	switch v {
	case abi.IisBoundFree:
		return IISBoundFree
	case abi.IisBoundLower:
		return IISBoundLower
	case abi.IisBoundUpper:
		return IISBoundUpper
	case abi.IisBoundBoxed:
		return IISBoundBoxed
	default:
		return IISBoundUnknown
	}
}

// IISStatus indicates whether a variable or constraint is in conflict in an IIS.
type IISStatus int

const (
	IISStatusUnknown IISStatus = iota
	IISStatusNotInConflict
	IISStatusMaybeInConflict
	IISStatusInConflict
)

func (s IISStatus) String() string {
	switch s {
	case IISStatusNotInConflict:
		return "NotInConflict"
	case IISStatusMaybeInConflict:
		return "MaybeInConflict"
	case IISStatusInConflict:
		return "InConflict"
	default:
		return "Unknown"
	}
}

func iisStatusFromABI(v abi.HighsInt) IISStatus {
	switch v {
	case abi.IisStatusNotInConflict:
		return IISStatusNotInConflict
	case abi.IisStatusMaybeInConflict:
		return IISStatusMaybeInConflict
	case abi.IisStatusInConflict:
		return IISStatusInConflict
	default:
		return IISStatusUnknown
	}
}

// IISVar identifies a variable and its conflicting bound in an IIS.
type IISVar struct {
	Var   Var
	Bound IISBoundStatus
}

// IISConstraint identifies a constraint and its conflicting bound in an IIS.
type IISConstraint struct {
	Constraint Constraint
	Bound      IISBoundStatus
}

// IISResult holds the Go-owned irreducible infeasibility subsystem returned by Model.IIS.
type IISResult struct {
	Vars               []IISVar
	Constraints        []IISConstraint
	VarStatuses        []IISStatus
	ConstraintStatuses []IISStatus
}

// IsEmpty reports whether no IIS conflicts were identified.
func (r *IISResult) IsEmpty() bool {
	return r == nil || (len(r.Vars) == 0 && len(r.Constraints) == 0)
}

// FeasibilityRelaxationSpec configures bound and RHS violation penalties for
// Model.FeasibilityRelaxation.
//
// Negative penalty values forbid violating the corresponding bound or RHS;
// positive values weight the L1 violation penalty; zero allows free violation.
// Any nil Local* slice falls back to the corresponding Global* penalty.
type FeasibilityRelaxationSpec struct {
	GlobalLowerPenalty  float64
	GlobalUpperPenalty  float64
	GlobalRHSPenalty    float64
	LocalLowerPenalties []float64
	LocalUpperPenalties []float64
	LocalRHSPenalties   []float64
}

// LinearObjective defines one objective for multi-objective lexicographic
// optimization via AddLinearObjective or SetLinearObjectives.
//
// Weight must be finite and non-zero; its sign selects minimization (> 0) or
// maximization (< 0) during lexicographic optimization. Higher Priority values
// are optimized first; AbsTolerance and RelTolerance bound allowed degradation
// of higher-priority objectives when optimizing lower-priority ones.
type LinearObjective struct {
	Weight       float64
	Offset       float64
	Coeffs       []float64
	AbsTolerance float64
	RelTolerance float64
	Priority     int
}

// CallbackType selects which HiGHS solver callback events to receive.
type CallbackType int

const (
	CallbackTypeUnknown CallbackType = iota
	CallbackLogging
	CallbackSimplexInterrupt
	CallbackIpmInterrupt
	CallbackMipSolution
	CallbackMipImprovingSolution
	CallbackMipLogging
	CallbackMipInterrupt
	CallbackMipGetCutPool
	CallbackMipUserSolution
	CallbackQpFirstFeasiblePoint
	CallbackQpInterrupt
	CallbackPdlpInterrupt
)

func (c CallbackType) String() string {
	switch c {
	case CallbackLogging:
		return "Logging"
	case CallbackSimplexInterrupt:
		return "SimplexInterrupt"
	case CallbackIpmInterrupt:
		return "IpmInterrupt"
	case CallbackMipSolution:
		return "MipSolution"
	case CallbackMipImprovingSolution:
		return "MipImprovingSolution"
	case CallbackMipLogging:
		return "MipLogging"
	case CallbackMipInterrupt:
		return "MipInterrupt"
	case CallbackMipGetCutPool:
		return "MipGetCutPool"
	case CallbackMipUserSolution:
		return "MipUserSolution"
	case CallbackQpFirstFeasiblePoint:
		return "QpFirstFeasiblePoint"
	case CallbackQpInterrupt:
		return "QpInterrupt"
	case CallbackPdlpInterrupt:
		return "PdlpInterrupt"
	default:
		return fmt.Sprintf("CallbackType(%d)", int(c))
	}
}

func (c CallbackType) toABI() (abi.HighsInt, bool) {
	switch c {
	case CallbackLogging:
		return abi.CallbackLogging, true
	case CallbackSimplexInterrupt:
		return abi.CallbackSimplexInterrupt, true
	case CallbackIpmInterrupt:
		return abi.CallbackIpmInterrupt, true
	case CallbackMipSolution:
		return abi.CallbackMipSolution, true
	case CallbackMipImprovingSolution:
		return abi.CallbackMipImprovingSolution, true
	case CallbackMipLogging:
		return abi.CallbackMipLogging, true
	case CallbackMipInterrupt:
		return abi.CallbackMipInterrupt, true
	case CallbackMipGetCutPool:
		return abi.CallbackMipGetCutPool, true
	case CallbackMipUserSolution:
		return abi.CallbackMipUserSolution, true
	case CallbackQpFirstFeasiblePoint:
		return abi.CallbackQpFirstFeasiblePoint, true
	case CallbackQpInterrupt:
		return abi.CallbackQpInterrupt, true
	case CallbackPdlpInterrupt:
		return abi.CallbackPdlpInterrupt, true
	default:
		return 0, false
	}
}

func callbackTypeFromABI(v abi.HighsInt) CallbackType {
	switch v {
	case abi.CallbackLogging:
		return CallbackLogging
	case abi.CallbackSimplexInterrupt:
		return CallbackSimplexInterrupt
	case abi.CallbackIpmInterrupt:
		return CallbackIpmInterrupt
	case abi.CallbackMipSolution:
		return CallbackMipSolution
	case abi.CallbackMipImprovingSolution:
		return CallbackMipImprovingSolution
	case abi.CallbackMipLogging:
		return CallbackMipLogging
	case abi.CallbackMipInterrupt:
		return CallbackMipInterrupt
	case abi.CallbackMipGetCutPool:
		return CallbackMipGetCutPool
	case abi.CallbackMipUserSolution:
		return CallbackMipUserSolution
	case abi.CallbackQpFirstFeasiblePoint:
		return CallbackQpFirstFeasiblePoint
	case abi.CallbackQpInterrupt:
		return CallbackQpInterrupt
	case abi.CallbackPdlpInterrupt:
		return CallbackPdlpInterrupt
	default:
		return CallbackTypeUnknown
	}
}

// CallbackEvent is a Go-owned snapshot of HiGHS callback telemetry.
// All fields and slices are safe to retain after the callback returns.
type CallbackEvent struct {
	Type                 CallbackType
	Message              string
	LogType              int
	RunningTime          float64
	SimplexIterations    int
	IPMIterations        int
	PDLPIterations       int
	QPASMIterations      int
	Objective            float64
	MIPNodeCount         int64
	MIPTotalLPIterations int64
	MIPPrimalBound       float64
	MIPDualBound         float64
	MIPGap               float64
	MIPSolution          []float64
	QPSolution           []float64
	CutPool              *CutPool
}

// CutPool holds a Go-owned snapshot of the MIP root-node cutting-plane pool
// delivered to CallbackMipGetCutPool callbacks.
//
// Each cut i in [0, NumCuts) is stored in CSR (row-wise) format:
//
//	Lower[i] <= sum_{k=Starts[i]}^{Starts[i+1]-1} Values[k] * x[Indices[k]] <= Upper[i]
//
// Starts has length NumCuts + 1 (when NumCuts > 0), with Starts[NumCuts] == len(Values).
// All slices are Go-owned copies safe to retain after the callback returns.
type CutPool struct {
	NumCols int
	NumCuts int
	Starts  []int32
	Indices []int32
	Values  []float64
	Lower   []float64
	Upper   []float64
}

// Cut returns the sparse linear terms and bounds [lower, upper] of cut i
// (0 <= i < NumCuts). Returns ok=false if cp is nil or i is out of range.
func (cp *CutPool) Cut(i int) (terms []Term, lower, upper float64, ok bool) {
	if cp == nil || i < 0 || i >= cp.NumCuts {
		return nil, 0, 0, false
	}
	if i+1 >= len(cp.Starts) || i >= len(cp.Lower) || i >= len(cp.Upper) {
		return nil, 0, 0, false
	}
	start := int(cp.Starts[i])
	end := int(cp.Starts[i+1])
	if start < 0 || end < start || end > len(cp.Indices) || end > len(cp.Values) {
		return nil, 0, 0, false
	}
	terms = make([]Term, end-start)
	for k := start; k < end; k++ {
		terms[k-start] = Term{
			Var:   Var(cp.Indices[k]),
			Coeff: cp.Values[k],
		}
	}
	return terms, cp.Lower[i], cp.Upper[i], true
}

// CallbackFunc handles HiGHS solver events during Model.Solve or
// Model.FeasibilityRelaxation.
//
// action is valid only for the duration of the callback invocation.
type CallbackFunc func(event CallbackEvent, action *CallbackAction)

// OptionType identifies the value type of a HiGHS solver option.
type OptionType int

const (
	OptionTypeUnknown OptionType = iota
	OptionTypeBool
	OptionTypeInt
	OptionTypeDouble
	OptionTypeString
)

func (o OptionType) String() string {
	switch o {
	case OptionTypeBool:
		return "Bool"
	case OptionTypeInt:
		return "Int"
	case OptionTypeDouble:
		return "Double"
	case OptionTypeString:
		return "String"
	default:
		return "Unknown"
	}
}

func optionTypeFromABI(v abi.HighsInt) OptionType {
	switch v {
	case abi.OptionTypeBool:
		return OptionTypeBool
	case abi.OptionTypeInt:
		return OptionTypeInt
	case abi.OptionTypeDouble:
		return OptionTypeDouble
	case abi.OptionTypeString:
		return OptionTypeString
	default:
		return OptionTypeUnknown
	}
}

// BoolOptionInfo reports the current and default values of a boolean option.
type BoolOptionInfo struct {
	Current bool
	Default bool
}

// IntOptionInfo reports the current, minimum, maximum, and default values of an integer option.
type IntOptionInfo struct {
	Current int
	Min     int
	Max     int
	Default int
}

// DoubleOptionInfo reports the current, minimum, maximum, and default values of a float option.
type DoubleOptionInfo struct {
	Current float64
	Min     float64
	Max     float64
	Default float64
}

// StringOptionInfo reports the current and default values of a string option.
type StringOptionInfo struct {
	Current string
	Default string
}

// RangingBound holds one direction (up or down) of LP sensitivity ranging data.
type RangingBound struct {
	Value     []float64
	Objective []float64
	InVar     []int32
	OutVar    []int32
}

// RangingResult holds Go-owned LP cost and bound sensitivity ranging arrays
// returned by Model.Ranging.
type RangingResult struct {
	ColCostUp    RangingBound
	ColCostDown  RangingBound
	ColBoundUp   RangingBound
	ColBoundDown RangingBound
	RowBoundUp   RangingBound
	RowBoundDown RangingBound
}

// SparseVector holds both the dense vector values and the nonzero indices
// returned by simplex basis linear-algebra routines.
type SparseVector struct {
	Values  []float64
	Indices []int32
}

// HessianOracle provides matrix-vector products Q*x on demand for convex QP
// optimization (0.5 * x^T Q x) without materializing Q explicitly.
type HessianOracle interface {
	// Product computes Q * x for a length-dim input vector x and returns a
	// length-dim output vector.
	Product(x []float64) ([]float64, error)
}

// HessianEntryOracle is an optional fast-path interface a HessianOracle may
// implement to return individual entries Q[i, j] directly.
type HessianEntryOracle interface {
	Entry(i, j int) (float64, error)
}

// HessianColumnOracle is an optional fast-path interface a HessianOracle may
// implement to return packed nonzero entries of column col of Q directly.
type HessianColumnOracle interface {
	Column(col int) (indices []int32, values []float64, err error)
}

// InfoType identifies the numeric type of a HiGHS solver info metric.
type InfoType int

const (
	InfoTypeUnknown InfoType = iota
	InfoTypeInt
	InfoTypeInt64
	InfoTypeDouble
)

func (t InfoType) String() string {
	switch t {
	case InfoTypeInt:
		return "Int"
	case InfoTypeInt64:
		return "Int64"
	case InfoTypeDouble:
		return "Double"
	default:
		return "Unknown"
	}
}

func infoTypeFromABI(v abi.HighsInt) InfoType {
	switch v {
	case abi.InfoTypeInt:
		return InfoTypeInt
	case abi.InfoTypeInt64:
		return InfoTypeInt64
	case abi.InfoTypeDouble:
		return InfoTypeDouble
	default:
		return InfoTypeUnknown
	}
}

// VarsData holds Go-owned variable attributes and column-wise constraint matrix
// entries returned by Model.VarsByRange or Model.VarsBySet.
type VarsData struct {
	Vars   []Var
	Costs  []float64
	Lowers []float64
	Uppers []float64
	A      SparseMatrix // MatrixFormatColwise; row indices in A.Indices
}

// ConstraintsData holds Go-owned constraint bounds and row-wise constraint
// matrix entries returned by Model.ConstraintsByRange or Model.ConstraintsBySet.
type ConstraintsData struct {
	Constraints []Constraint
	Lowers      []float64
	Uppers      []float64
	A           SparseMatrix // MatrixFormatRowwise; column indices in A.Indices
}

// MIPSolutionPoolMode controls which MIP primal solutions are recorded during
// Model.Solve for retrieval via Model.SavedMIPSolutions.
type MIPSolutionPoolMode int

const (
	// MIPSolutionPoolOff disables MIP solution history collection (default).
	MIPSolutionPoolOff MIPSolutionPoolMode = iota
	// MIPSolutionPoolImproving records every strictly improving MIP incumbent
	// (matching HiGHS C++ mip_improving_solution_save / getSavedMipSolutions).
	MIPSolutionPoolImproving
	// MIPSolutionPoolAllFeasible records every feasible MIP primal solution
	// reported via CallbackMipSolution.
	MIPSolutionPoolAllFeasible
)

func (m MIPSolutionPoolMode) String() string {
	switch m {
	case MIPSolutionPoolOff:
		return "Off"
	case MIPSolutionPoolImproving:
		return "Improving"
	case MIPSolutionPoolAllFeasible:
		return "AllFeasible"
	default:
		return fmt.Sprintf("MIPSolutionPoolMode(%d)", int(m))
	}
}

func (m MIPSolutionPoolMode) valid() bool {
	return m == MIPSolutionPoolOff || m == MIPSolutionPoolImproving || m == MIPSolutionPoolAllFeasible
}

// SavedMIPSolution holds one Go-owned MIP primal solution snapshot recorded
// during Model.Solve. It remains safe to inspect after Model.Close.
type SavedMIPSolution struct {
	Objective      float64
	ColValues      []float64
	RunningTime    float64
	MIPNodeCount   int64
	MIPPrimalBound float64
	MIPDualBound   float64
	MIPGap         float64
}

// Value returns the primal solution value for variable v, or 0 if unavailable
// or out of bounds.
func (s SavedMIPSolution) Value(v Var) float64 {
	if v < 0 || int(v) >= len(s.ColValues) {
		return 0
	}
	return s.ColValues[v]
}
