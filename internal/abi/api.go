package abi

import "unsafe"

// API holds all bound HiGHS C API function pointers for a loaded libhighs instance.
//
// Ownership and lifetime conventions:
//   - "owned handle": returned by Highs_create; caller must call Highs_destroy exactly once.
//   - "borrowed ptr": pointer passed to C is only read/written for the duration of the call;
//     caller must keep the backing Go slice/value alive across the call.
//   - "borrowed static C string": returned const char* points to static storage inside libhighs;
//     caller must copy via GoString and must never free it.
//
// Every field in API MUST be a func registered in (*API).symbols().
// This invariant is enforced by TestSymbolsCoverEveryAPIField.
type API struct {
	// Version & ABI introspection.
	// Version returns a borrowed static C string (e.g. "1.16.0").
	Version func() *byte
	// VersionMajor returns the major version number.
	VersionMajor func() HighsInt
	// VersionMinor returns the minor version number.
	VersionMinor func() HighsInt
	// VersionPatch returns the patch version number.
	VersionPatch func() HighsInt
	// GetSizeofHighsInt returns sizeof(HighsInt) in bytes for the loaded library.
	// highs is a borrowed handle.
	GetSizeofHighsInt func(highs uintptr) HighsInt
	// GetInfinity returns HiGHS's internal infinity constant.
	// highs is a borrowed handle.
	GetInfinity func(highs uintptr) float64

	// Instance lifecycle.
	// Create allocates and returns an owned HiGHS instance handle (0 on OOM).
	Create func() uintptr
	// Destroy frees an owned HiGHS instance handle created by Create.
	Destroy func(highs uintptr)
	// Clear resets options and clears the model on a borrowed handle.
	Clear func(highs uintptr) HighsInt
	// ClearModel removes all variables and constraints on a borrowed handle.
	ClearModel func(highs uintptr) HighsInt
	// ClearSolver clears solution data on a borrowed handle.
	ClearSolver func(highs uintptr) HighsInt
	// ReleaseMemory clears solver state and shrinks internal vectors on a borrowed handle.
	ReleaseMemory func(highs uintptr) HighsInt
	// ResetThreadScheduler releases thread-local scheduler resources on the calling OS thread.
	ResetThreadScheduler func(blocking HighsInt)

	// Incremental & batch model construction.
	// All array pointers are borrowed for the duration of the call.
	AddCol    func(highs uintptr, cost, lower, upper float64, numNewNz HighsInt, index *HighsInt, value *float64) HighsInt
	AddCols   func(highs uintptr, numNewCol HighsInt, costs, lower, upper *float64, numNewNz HighsInt, starts, index *HighsInt, value *float64) HighsInt
	AddRow    func(highs uintptr, lower, upper float64, numNewNz HighsInt, index *HighsInt, value *float64) HighsInt
	AddRows   func(highs uintptr, numNewRow HighsInt, lower, upper *float64, numNewNz HighsInt, starts, index *HighsInt, value *float64) HighsInt
	PassModel func(
		highs uintptr,
		numCol, numRow, numNz, qNumNz, aFormat, qFormat, sense HighsInt,
		offset float64,
		colCost, colLower, colUpper, rowLower, rowUpper *float64,
		aStart, aIndex *HighsInt, aValue *float64,
		qStart, qIndex *HighsInt, qValue *float64,
		integrality *HighsInt,
	) HighsInt
	PassHessian func(highs uintptr, dim, numNz, format HighsInt, start, index *HighsInt, value *float64) HighsInt

	// Model modification (single & bulk) and deletion.
	// highs and all slice pointers are borrowed for the duration of the call.
	ChangeObjectiveSense       func(highs uintptr, sense HighsInt) HighsInt
	ChangeObjectiveOffset      func(highs uintptr, offset float64) HighsInt
	ChangeColIntegrality       func(highs uintptr, col, integrality HighsInt) HighsInt
	ChangeColsIntegralityBySet func(highs uintptr, numSetEntries HighsInt, set, integrality *HighsInt) HighsInt
	ClearIntegrality           func(highs uintptr) HighsInt
	ChangeColCost              func(highs uintptr, col HighsInt, cost float64) HighsInt
	ChangeColsCostBySet        func(highs uintptr, numSetEntries HighsInt, set *HighsInt, cost *float64) HighsInt
	ChangeColBounds            func(highs uintptr, col HighsInt, lower, upper float64) HighsInt
	ChangeColsBoundsBySet      func(highs uintptr, numSetEntries HighsInt, set *HighsInt, lower, upper *float64) HighsInt
	ChangeRowBounds            func(highs uintptr, row HighsInt, lower, upper float64) HighsInt
	ChangeRowsBoundsBySet      func(highs uintptr, numSetEntries HighsInt, set *HighsInt, lower, upper *float64) HighsInt
	ChangeCoeff                func(highs uintptr, row, col HighsInt, value float64) HighsInt
	DeleteColsByRange          func(highs uintptr, fromCol, toCol HighsInt) HighsInt
	DeleteColsBySet            func(highs uintptr, numSetEntries HighsInt, set *HighsInt) HighsInt
	DeleteRowsByRange          func(highs uintptr, fromRow, toRow HighsInt) HighsInt
	DeleteRowsBySet            func(highs uintptr, numSetEntries HighsInt, set *HighsInt) HighsInt

	// Model, variable, and constraint naming.
	// All string pointers and output name buffers (length >= MaxStringLength) are borrowed.
	PassModelName func(highs uintptr, name *byte) HighsInt
	PassColName   func(highs uintptr, col HighsInt, name *byte) HighsInt
	PassRowName   func(highs uintptr, row HighsInt, name *byte) HighsInt
	GetColName    func(highs uintptr, col HighsInt, name *byte) HighsInt
	GetRowName    func(highs uintptr, row HighsInt, name *byte) HighsInt
	GetColByName  func(highs uintptr, name *byte, col *HighsInt) HighsInt
	GetRowByName  func(highs uintptr, name *byte, row *HighsInt) HighsInt

	// Model, solution, and option file I/O.
	// All filename pointers are borrowed NUL-terminated C strings.
	ReadModel              func(highs uintptr, filename *byte) HighsInt
	WriteModel             func(highs uintptr, filename *byte) HighsInt
	WritePresolvedModel    func(highs uintptr, filename *byte) HighsInt
	WriteSolution          func(highs uintptr, filename *byte) HighsInt
	WriteSolutionPretty    func(highs uintptr, filename *byte) HighsInt
	ReadOptions            func(highs uintptr, filename *byte) HighsInt
	WriteOptions           func(highs uintptr, filename *byte) HighsInt
	WriteOptionsDeviations func(highs uintptr, filename *byte) HighsInt

	// Model dimension queries.
	// highs is a borrowed handle.
	GetNumCol func(highs uintptr) HighsInt
	GetNumRow func(highs uintptr) HighsInt
	GetNumNz  func(highs uintptr) HighsInt

	// Solver options.
	// All option/value string pointers and output pointers are borrowed for the call.
	SetBoolOptionValue   func(highs uintptr, option *byte, value HighsInt) HighsInt
	SetIntOptionValue    func(highs uintptr, option *byte, value HighsInt) HighsInt
	SetDoubleOptionValue func(highs uintptr, option *byte, value float64) HighsInt
	SetStringOptionValue func(highs uintptr, option *byte, value *byte) HighsInt
	GetBoolOptionValue   func(highs uintptr, option *byte, value *HighsInt) HighsInt
	GetIntOptionValue    func(highs uintptr, option *byte, value *HighsInt) HighsInt
	GetDoubleOptionValue func(highs uintptr, option *byte, value *float64) HighsInt
	GetStringOptionValue func(highs uintptr, option *byte, value *byte) HighsInt

	// Solving, clocks, and callbacks.
	// ZeroAllClocks resets cumulative run clocks on a borrowed handle.
	ZeroAllClocks func(highs uintptr) HighsInt
	// Run optimizes the model on a borrowed handle.
	Run func(highs uintptr) HighsInt
	// SetCallback registers a process-lived C callback function pointer and opaque
	// userCallbackData token (non-pointer integer ID) on a borrowed handle.
	SetCallback               func(highs uintptr, userCallback, userCallbackData uintptr) HighsInt
	StartCallback             func(highs uintptr, callbackType HighsInt) HighsInt
	StopCallback              func(highs uintptr, callbackType HighsInt) HighsInt
	GetCallbackDataOutItem    func(dataOut unsafe.Pointer, itemName *byte) unsafe.Pointer
	SetCallbackSolution       func(dataIn *CallbackDataIn, numEntries HighsInt, value *float64) HighsInt
	SetCallbackSparseSolution func(dataIn *CallbackDataIn, numEntries HighsInt, index *HighsInt, value *float64) HighsInt
	RepairCallbackSolution    func(dataIn *CallbackDataIn) HighsInt

	// Multi-objective lexicographic optimization.
	// highs and all slice pointers are borrowed for the duration of the call.
	AddLinearObjective    func(highs uintptr, weight, offset float64, coefficients *float64, absTol, relTol float64, priority HighsInt) HighsInt
	PassLinearObjectives  func(highs uintptr, numObj HighsInt, weight, offset, coefficients, absTol, relTol *float64, priority *HighsInt) HighsInt
	ClearLinearObjectives func(highs uintptr) HighsInt

	// Infeasibility diagnostics, feasibility relaxation, and rays.
	// highs and all output/input slice pointers are borrowed for the duration of the call.
	GetIis                        func(highs uintptr, iisNumCol, iisNumRow, colIndex, rowIndex, colBound, rowBound, colStatus, rowStatus *HighsInt) HighsInt
	FeasibilityRelaxation         func(highs uintptr, globalLower, globalUpper, globalRHS float64, localLower, localUpper, localRHS *float64) HighsInt
	GetPrimalRay                  func(highs uintptr, hasRay *HighsInt, rayValue *float64) HighsInt
	GetDualRay                    func(highs uintptr, hasRay *HighsInt, rayValue *float64) HighsInt
	GetDualUnboundednessDirection func(highs uintptr, hasDir *HighsInt, dirValue *float64) HighsInt

	// Warm start, basis, solution, and solve info extraction.
	// All output/input buffers and info name strings are borrowed for the duration of the call.
	// Note: Highs_setSolution takes (col_value, row_value, col_dual, row_dual),
	// whereas Highs_getSolution takes (col_value, col_dual, row_value, row_dual).
	GetModelStatus     func(highs uintptr) HighsInt
	GetObjectiveValue  func(highs uintptr) float64
	GetSolution        func(highs uintptr, colValue, colDual, rowValue, rowDual *float64) HighsInt
	SetSolution        func(highs uintptr, colValue, rowValue, colDual, rowDual *float64) HighsInt
	SetSparseSolution  func(highs uintptr, numEntries HighsInt, index *HighsInt, value *float64) HighsInt
	GetBasis           func(highs uintptr, colStatus, rowStatus *HighsInt) HighsInt
	SetBasis           func(highs uintptr, colStatus, rowStatus *HighsInt) HighsInt
	SetLogicalBasis    func(highs uintptr) HighsInt
	GetRunTime         func(highs uintptr) float64
	GetIntInfoValue    func(highs uintptr, info *byte, value *HighsInt) HighsInt
	GetInt64InfoValue  func(highs uintptr, info *byte, value *int64) HighsInt
	GetDoubleInfoValue func(highs uintptr, info *byte, value *float64) HighsInt
}

type symbolSpec struct {
	name string
	fptr any
}

func (a *API) symbols() []symbolSpec {
	return []symbolSpec{
		// Version & ABI
		{name: "Highs_version", fptr: &a.Version},
		{name: "Highs_versionMajor", fptr: &a.VersionMajor},
		{name: "Highs_versionMinor", fptr: &a.VersionMinor},
		{name: "Highs_versionPatch", fptr: &a.VersionPatch},
		{name: "Highs_getSizeofHighsInt", fptr: &a.GetSizeofHighsInt},
		{name: "Highs_getInfinity", fptr: &a.GetInfinity},

		// Lifecycle & memory reclamation
		{name: "Highs_create", fptr: &a.Create},
		{name: "Highs_destroy", fptr: &a.Destroy},
		{name: "Highs_clear", fptr: &a.Clear},
		{name: "Highs_clearModel", fptr: &a.ClearModel},
		{name: "Highs_clearSolver", fptr: &a.ClearSolver},
		{name: "Highs_releaseMemory", fptr: &a.ReleaseMemory},
		{name: "Highs_resetThreadScheduler", fptr: &a.ResetThreadScheduler},

		// Model construction
		{name: "Highs_addCol", fptr: &a.AddCol},
		{name: "Highs_addCols", fptr: &a.AddCols},
		{name: "Highs_addRow", fptr: &a.AddRow},
		{name: "Highs_addRows", fptr: &a.AddRows},
		{name: "Highs_passModel", fptr: &a.PassModel},
		{name: "Highs_passHessian", fptr: &a.PassHessian},

		// Model modification & deletion
		{name: "Highs_changeObjectiveSense", fptr: &a.ChangeObjectiveSense},
		{name: "Highs_changeObjectiveOffset", fptr: &a.ChangeObjectiveOffset},
		{name: "Highs_changeColIntegrality", fptr: &a.ChangeColIntegrality},
		{name: "Highs_changeColsIntegralityBySet", fptr: &a.ChangeColsIntegralityBySet},
		{name: "Highs_clearIntegrality", fptr: &a.ClearIntegrality},
		{name: "Highs_changeColCost", fptr: &a.ChangeColCost},
		{name: "Highs_changeColsCostBySet", fptr: &a.ChangeColsCostBySet},
		{name: "Highs_changeColBounds", fptr: &a.ChangeColBounds},
		{name: "Highs_changeColsBoundsBySet", fptr: &a.ChangeColsBoundsBySet},
		{name: "Highs_changeRowBounds", fptr: &a.ChangeRowBounds},
		{name: "Highs_changeRowsBoundsBySet", fptr: &a.ChangeRowsBoundsBySet},
		{name: "Highs_changeCoeff", fptr: &a.ChangeCoeff},
		{name: "Highs_deleteColsByRange", fptr: &a.DeleteColsByRange},
		{name: "Highs_deleteColsBySet", fptr: &a.DeleteColsBySet},
		{name: "Highs_deleteRowsByRange", fptr: &a.DeleteRowsByRange},
		{name: "Highs_deleteRowsBySet", fptr: &a.DeleteRowsBySet},

		// Naming
		{name: "Highs_passModelName", fptr: &a.PassModelName},
		{name: "Highs_passColName", fptr: &a.PassColName},
		{name: "Highs_passRowName", fptr: &a.PassRowName},
		{name: "Highs_getColName", fptr: &a.GetColName},
		{name: "Highs_getRowName", fptr: &a.GetRowName},
		{name: "Highs_getColByName", fptr: &a.GetColByName},
		{name: "Highs_getRowByName", fptr: &a.GetRowByName},

		// File I/O
		{name: "Highs_readModel", fptr: &a.ReadModel},
		{name: "Highs_writeModel", fptr: &a.WriteModel},
		{name: "Highs_writePresolvedModel", fptr: &a.WritePresolvedModel},
		{name: "Highs_writeSolution", fptr: &a.WriteSolution},
		{name: "Highs_writeSolutionPretty", fptr: &a.WriteSolutionPretty},
		{name: "Highs_readOptions", fptr: &a.ReadOptions},
		{name: "Highs_writeOptions", fptr: &a.WriteOptions},
		{name: "Highs_writeOptionsDeviations", fptr: &a.WriteOptionsDeviations},

		// Model dimension queries
		{name: "Highs_getNumCol", fptr: &a.GetNumCol},
		{name: "Highs_getNumRow", fptr: &a.GetNumRow},
		{name: "Highs_getNumNz", fptr: &a.GetNumNz},

		// Options
		{name: "Highs_setBoolOptionValue", fptr: &a.SetBoolOptionValue},
		{name: "Highs_setIntOptionValue", fptr: &a.SetIntOptionValue},
		{name: "Highs_setDoubleOptionValue", fptr: &a.SetDoubleOptionValue},
		{name: "Highs_setStringOptionValue", fptr: &a.SetStringOptionValue},
		{name: "Highs_getBoolOptionValue", fptr: &a.GetBoolOptionValue},
		{name: "Highs_getIntOptionValue", fptr: &a.GetIntOptionValue},
		{name: "Highs_getDoubleOptionValue", fptr: &a.GetDoubleOptionValue},
		{name: "Highs_getStringOptionValue", fptr: &a.GetStringOptionValue},

		// Solving, clocks, and callbacks
		{name: "Highs_zeroAllClocks", fptr: &a.ZeroAllClocks},
		{name: "Highs_run", fptr: &a.Run},
		{name: "Highs_setCallback", fptr: &a.SetCallback},
		{name: "Highs_startCallback", fptr: &a.StartCallback},
		{name: "Highs_stopCallback", fptr: &a.StopCallback},
		{name: "Highs_getCallbackDataOutItem", fptr: &a.GetCallbackDataOutItem},
		{name: "Highs_setCallbackSolution", fptr: &a.SetCallbackSolution},
		{name: "Highs_setCallbackSparseSolution", fptr: &a.SetCallbackSparseSolution},
		{name: "Highs_repairCallbackSolution", fptr: &a.RepairCallbackSolution},

		// Multi-objective optimization
		{name: "Highs_addLinearObjective", fptr: &a.AddLinearObjective},
		{name: "Highs_passLinearObjectives", fptr: &a.PassLinearObjectives},
		{name: "Highs_clearLinearObjectives", fptr: &a.ClearLinearObjectives},

		// Diagnostics, relaxation, and rays
		{name: "Highs_getIis", fptr: &a.GetIis},
		{name: "Highs_feasibilityRelaxation", fptr: &a.FeasibilityRelaxation},
		{name: "Highs_getPrimalRay", fptr: &a.GetPrimalRay},
		{name: "Highs_getDualRay", fptr: &a.GetDualRay},
		{name: "Highs_getDualUnboundednessDirection", fptr: &a.GetDualUnboundednessDirection},

		// Warm start, basis, solution & info
		{name: "Highs_getModelStatus", fptr: &a.GetModelStatus},
		{name: "Highs_getObjectiveValue", fptr: &a.GetObjectiveValue},
		{name: "Highs_getSolution", fptr: &a.GetSolution},
		{name: "Highs_setSolution", fptr: &a.SetSolution},
		{name: "Highs_setSparseSolution", fptr: &a.SetSparseSolution},
		{name: "Highs_getBasis", fptr: &a.GetBasis},
		{name: "Highs_setBasis", fptr: &a.SetBasis},
		{name: "Highs_setLogicalBasis", fptr: &a.SetLogicalBasis},
		{name: "Highs_getRunTime", fptr: &a.GetRunTime},
		{name: "Highs_getIntInfoValue", fptr: &a.GetIntInfoValue},
		{name: "Highs_getInt64InfoValue", fptr: &a.GetInt64InfoValue},
		{name: "Highs_getDoubleInfoValue", fptr: &a.GetDoubleInfoValue},
	}
}

func (a *API) bindAll(handle uintptr) error {
	specs := a.symbols()
	addrs := make([]uintptr, len(specs))
	for i, spec := range specs {
		addr, err := lookupSymbol(handle, spec.name)
		if err != nil {
			return err
		}
		addrs[i] = addr
	}
	for i, spec := range specs {
		registerFunc(spec.fptr, addrs[i])
	}
	return nil
}
