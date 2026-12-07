package abi

// HighsInt is the C integer type used by the pinned HiGHS v1.16.1 shared libraries.
// Verified against highs_c_api.h and Highs_getSizeofHighsInt() == 4.
type HighsInt = int32

// ExpectedSizeofHighsInt is the required byte width of C HighsInt.
const ExpectedSizeofHighsInt HighsInt = 4

// MaxStringLength matches kHighsMaximumStringLength in highs_c_api.h.
const MaxStringLength = 512

// Return status codes (kHighsStatus* in highs_c_api.h).
const (
	StatusError   HighsInt = -1
	StatusOK      HighsInt = 0
	StatusWarning HighsInt = 1
)

// Variable integrality types (kHighsVarType* in highs_c_api.h).
const (
	VarTypeContinuous      HighsInt = 0
	VarTypeInteger         HighsInt = 1
	VarTypeSemiContinuous  HighsInt = 2
	VarTypeSemiInteger     HighsInt = 3
	VarTypeImplicitInteger HighsInt = 4
)

// Option types (kHighsOptionType* in highs_c_api.h).
const (
	OptionTypeBool   HighsInt = 0
	OptionTypeInt    HighsInt = 1
	OptionTypeDouble HighsInt = 2
	OptionTypeString HighsInt = 3
)

// Info types (kHighsInfoType* in highs_c_api.h).
const (
	InfoTypeInt64  HighsInt = -1
	InfoTypeInt    HighsInt = 1
	InfoTypeDouble HighsInt = 2
)

// Objective sense (kHighsObjSense* in highs_c_api.h).
const (
	ObjSenseMinimize HighsInt = 1
	ObjSenseMaximize HighsInt = -1
)

// Sparse constraint matrix formats (kHighsMatrixFormat* in highs_c_api.h).
const (
	MatrixFormatColwise HighsInt = 1
	MatrixFormatRowwise HighsInt = 2
)

// Hessian formats (kHighsHessianFormat* in highs_c_api.h).
const (
	HessianFormatTriangular HighsInt = 1
	HessianFormatSquare     HighsInt = 2
)

// Solution status values (kHighsSolutionStatus* in highs_c_api.h).
const (
	SolutionStatusNone       HighsInt = 0
	SolutionStatusInfeasible HighsInt = 1
	SolutionStatusFeasible   HighsInt = 2
)

// Basis validity values (kHighsBasisValidity* in highs_c_api.h).
const (
	BasisValidityInvalid HighsInt = 0
	BasisValidityValid   HighsInt = 1
)

// Basis status values (kHighsBasisStatus* in highs_c_api.h).
const (
	BasisStatusLower    HighsInt = 0
	BasisStatusBasic    HighsInt = 1
	BasisStatusUpper    HighsInt = 2
	BasisStatusZero     HighsInt = 3
	BasisStatusNonbasic HighsInt = 4
)

// Model status values (kHighsModelStatus* in highs_c_api.h v1.16.1).
const (
	ModelStatusNotset                HighsInt = 0
	ModelStatusLoadError             HighsInt = 1
	ModelStatusModelError            HighsInt = 2
	ModelStatusPresolveError         HighsInt = 3
	ModelStatusSolveError            HighsInt = 4
	ModelStatusPostsolveError        HighsInt = 5
	ModelStatusModelEmpty            HighsInt = 6
	ModelStatusOptimal               HighsInt = 7
	ModelStatusInfeasible            HighsInt = 8
	ModelStatusUnboundedOrInfeasible HighsInt = 9
	ModelStatusUnbounded             HighsInt = 10
	ModelStatusObjectiveBound        HighsInt = 11
	ModelStatusObjectiveTarget       HighsInt = 12
	ModelStatusTimeLimit             HighsInt = 13
	ModelStatusIterationLimit        HighsInt = 14
	ModelStatusUnknown               HighsInt = 15
	ModelStatusSolutionLimit         HighsInt = 16
	ModelStatusInterrupt             HighsInt = 17
	ModelStatusMemoryLimit           HighsInt = 18
	ModelStatusHighsInterrupt        HighsInt = 19
)

// Callback types (kHighsCallback* in highs_c_api.h v1.16.1).
const (
	CallbackLogging                  HighsInt = 0
	CallbackSimplexInterrupt         HighsInt = 1
	CallbackIpmInterrupt             HighsInt = 2
	CallbackMipSolution              HighsInt = 3
	CallbackMipImprovingSolution     HighsInt = 4
	CallbackMipLogging               HighsInt = 5
	CallbackMipInterrupt             HighsInt = 6
	CallbackMipGetCutPool            HighsInt = 7
	CallbackMipDefineLazyConstraints HighsInt = 8
	CallbackMipUserSolution          HighsInt = 9
	CallbackQpFirstFeasiblePoint     HighsInt = 10
	CallbackQpInterrupt              HighsInt = 11
	CallbackPdlpInterrupt            HighsInt = 12
)

// IIS strategy constants (kHighsIisStrategy* in highs_c_api.h v1.16.1).
const (
	IisStrategyLight             HighsInt = 0
	IisStrategyFromLpRowPriority HighsInt = 6
	IisStrategyFromLpColPriority HighsInt = 14
)

// IIS bound status constants (kHighsIisBound* in highs_c_api.h v1.16.1).
const (
	IisBoundFree  HighsInt = 1
	IisBoundLower HighsInt = 2
	IisBoundUpper HighsInt = 3
	IisBoundBoxed HighsInt = 4
)

// IIS conflict status constants (kHighsIisStatus* in highs_c_api.h v1.16.1).
const (
	IisStatusNotInConflict   HighsInt = -1
	IisStatusMaybeInConflict HighsInt = 0
	IisStatusInConflict      HighsInt = 1
)

// Callback data-out item names for Highs_getCallbackDataOutItem.
const (
	CallbackDataOutLogType               = "log_type"
	CallbackDataOutRunningTime           = "running_time"
	CallbackDataOutSimplexIterationCount = "simplex_iteration_count"
	CallbackDataOutIpmIterationCount     = "ipm_iteration_count"
	CallbackDataOutPdlpIterationCount    = "pdlp_iteration_count"
	CallbackDataOutQpasmIterationCount   = "qpasm_iteration_count"
	CallbackDataOutObjectiveValue        = "objective_function_value"
	CallbackDataOutMipNodeCount          = "mip_node_count"
	CallbackDataOutMipTotalLpIterations  = "mip_total_lp_iterations"
	CallbackDataOutMipPrimalBound        = "mip_primal_bound"
	CallbackDataOutMipDualBound          = "mip_dual_bound"
	CallbackDataOutMipGap                = "mip_gap"
	CallbackDataOutMipSolution           = "mip_solution"
	CallbackDataOutCutpoolNumCol         = "cutpool_num_col"
	CallbackDataOutCutpoolNumCut         = "cutpool_num_cut"
	CallbackDataOutCutpoolNumNz          = "cutpool_num_nz"
	CallbackDataOutCutpoolStart          = "cutpool_start"
	CallbackDataOutCutpoolIndex          = "cutpool_index"
	CallbackDataOutCutpoolValue          = "cutpool_value"
	CallbackDataOutCutpoolLower          = "cutpool_lower"
	CallbackDataOutCutpoolUpper          = "cutpool_upper"
	CallbackDataOutQpSolution            = "qp_solution"
)

// Hessian oracle call types (kHighsHessianOracleCallType* in highs_c_api.h v1.16.1).
const (
	HessianOracleCallTypeEntry   HighsInt = 0
	HessianOracleCallTypeColumn  HighsInt = 1
	HessianOracleCallTypeProduct HighsInt = 2
)
