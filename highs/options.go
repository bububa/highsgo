package highs

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"time"

	"github.com/bububa/highsgo/internal/abi"
)

// ModelOption configures a Model during Library.NewModel.
type ModelOption func(*Model) error

// WithTimeLimit sets the solver wall-clock time limit.
func WithTimeLimit(d time.Duration) ModelOption {
	return func(m *Model) error {
		return m.SetTimeLimit(d)
	}
}

// WithThreads sets the number of solver threads (0 lets HiGHS choose).
func WithThreads(n int) ModelOption {
	return func(m *Model) error {
		return m.SetThreads(n)
	}
}

// WithOutputFlag enables or disables HiGHS console output logging.
func WithOutputFlag(enabled bool) ModelOption {
	return func(m *Model) error {
		return m.SetOutputFlag(enabled)
	}
}

// WithMIPRelGap sets the MIP relative optimality gap tolerance (mip_rel_gap).
func WithMIPRelGap(gap float64) ModelOption {
	return func(m *Model) error {
		return m.SetMIPRelGap(gap)
	}
}

// WithMIPAbsGap sets the MIP absolute optimality gap tolerance (mip_abs_gap).
func WithMIPAbsGap(gap float64) ModelOption {
	return func(m *Model) error {
		return m.SetMIPAbsGap(gap)
	}
}

// WithRandomSeed sets HiGHS's deterministic random seed (random_seed).
func WithRandomSeed(seed int) ModelOption {
	return func(m *Model) error {
		return m.SetRandomSeed(seed)
	}
}

// WithPresolve sets HiGHS's presolve option ("choose", "on", or "off").
func WithPresolve(mode string) ModelOption {
	return func(m *Model) error {
		return m.SetOptionString("presolve", mode)
	}
}

// WithSolver sets HiGHS's LP solver option ("choose", "simplex", "ipm", "pdlp", etc.).
func WithSolver(solver string) ModelOption {
	return func(m *Model) error {
		return m.SetOptionString("solver", solver)
	}
}

// WithParallel sets HiGHS's parallel option ("choose", "on", or "off").
func WithParallel(mode string) ModelOption {
	return func(m *Model) error {
		return m.SetOptionString("parallel", mode)
	}
}

// WithIISStrategy sets HiGHS's IIS computation strategy (iis_strategy).
func WithIISStrategy(strategy IISStrategy) ModelOption {
	return func(m *Model) error {
		return m.SetIISStrategy(strategy)
	}
}

// WithSaveMIPSolutions enables or disables saving strictly improving MIP
// incumbents during Model.Solve for retrieval via Model.SavedMIPSolutions
// (equivalent to WithMIPSolutionPool(MIPSolutionPoolImproving, 0) when true).
func WithSaveMIPSolutions(enable bool) ModelOption {
	return func(m *Model) error {
		if enable {
			return m.SetMIPSolutionPool(MIPSolutionPoolImproving, 0)
		}
		return m.SetMIPSolutionPool(MIPSolutionPoolOff, 0)
	}
}

// WithMIPSolutionPool configures MIP solution history collection mode and
// optional retention limit (0 = unlimited; > 0 retains the latest maxSolutions).
func WithMIPSolutionPool(mode MIPSolutionPoolMode, maxSolutions int) ModelOption {
	return func(m *Model) error {
		return m.SetMIPSolutionPool(mode, maxSolutions)
	}
}

// SetTimeLimit sets the solver time limit in seconds. Negative durations return ErrInvalidInput.
func (m *Model) SetTimeLimit(d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("%w: time limit must be non-negative, got %v", ErrInvalidInput, d)
	}
	return m.SetOptionFloat("time_limit", d.Seconds())
}

// SetThreads sets the number of threads HiGHS may use. Negative values return ErrInvalidInput.
func (m *Model) SetThreads(n int) error {
	if n < 0 || n > math.MaxInt32 {
		return fmt.Errorf("%w: threads must be in [0, %d], got %d", ErrInvalidInput, math.MaxInt32, n)
	}
	return m.SetOptionInt("threads", n)
}

// SetOutputFlag enables or disables HiGHS output logging.
func (m *Model) SetOutputFlag(enabled bool) error {
	return m.SetOptionBool("output_flag", enabled)
}

// SetMIPRelGap sets the relative MIP optimality gap tolerance.
func (m *Model) SetMIPRelGap(gap float64) error {
	if math.IsNaN(gap) || math.IsInf(gap, 0) || gap < 0 {
		return fmt.Errorf("%w: mip_rel_gap must be finite and >= 0, got %v", ErrInvalidInput, gap)
	}
	return m.SetOptionFloat("mip_rel_gap", gap)
}

// SetMIPAbsGap sets the absolute MIP optimality gap tolerance.
func (m *Model) SetMIPAbsGap(gap float64) error {
	if math.IsNaN(gap) || math.IsInf(gap, 0) || gap < 0 {
		return fmt.Errorf("%w: mip_abs_gap must be finite and >= 0, got %v", ErrInvalidInput, gap)
	}
	return m.SetOptionFloat("mip_abs_gap", gap)
}

// SetRandomSeed sets HiGHS's random seed.
func (m *Model) SetRandomSeed(seed int) error {
	if seed < 0 || seed > math.MaxInt32 {
		return fmt.Errorf("%w: random_seed must be in [0, %d], got %d", ErrInvalidInput, math.MaxInt32, seed)
	}
	return m.SetOptionInt("random_seed", seed)
}

// SetIISStrategy sets the IIS computation strategy (iis_strategy).
func (m *Model) SetIISStrategy(strategy IISStrategy) error {
	v, ok := strategy.toABI()
	if !ok {
		return fmt.Errorf("%w: invalid IISStrategy %v", ErrInvalidInput, strategy)
	}
	return m.SetOptionInt("iis_strategy", int(v))
}

// SetOptionBool sets a boolean HiGHS option by name.
func (m *Model) SetOptionBool(name string, value bool) error {
	cname, err := validateOptionName(name)
	if err != nil {
		return err
	}
	var iv abi.HighsInt
	if value {
		iv = 1
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.SetBoolOptionValue(m.handle, &cname[0], iv)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: SetBoolOptionValue(%q) failed", ErrNativeCall, name)
	}
	return nil
}

// SetOptionInt sets an integer HiGHS option by name.
func (m *Model) SetOptionInt(name string, value int) error {
	cname, err := validateOptionName(name)
	if err != nil {
		return err
	}
	if value < math.MinInt32 || value > math.MaxInt32 {
		return fmt.Errorf("%w: int option %q value %d overflows int32", ErrInvalidInput, name, value)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.SetIntOptionValue(m.handle, &cname[0], abi.HighsInt(value))
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: SetIntOptionValue(%q) failed", ErrNativeCall, name)
	}
	return nil
}

// SetOptionFloat sets a floating-point HiGHS option by name.
func (m *Model) SetOptionFloat(name string, value float64) error {
	cname, err := validateOptionName(name)
	if err != nil {
		return err
	}
	if math.IsNaN(value) {
		return fmt.Errorf("%w: option %q cannot be NaN", ErrInvalidInput, name)
	}
	if name == "time_limit" && value < 0 {
		return fmt.Errorf("%w: time_limit must be >= 0, got %v", ErrInvalidInput, value)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	val := value
	if math.IsInf(val, +1) {
		val = m.inf
	} else if math.IsInf(val, -1) {
		val = -m.inf
	}

	rc := m.api.SetDoubleOptionValue(m.handle, &cname[0], val)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: SetDoubleOptionValue(%q) failed", ErrNativeCall, name)
	}
	if name == "time_limit" {
		if math.IsInf(value, +1) {
			m.hasTimeLimit = false
			m.timeLimit = 0
		} else {
			m.hasTimeLimit = true
			m.timeLimit = value
		}
	}
	return nil
}

// SetOptionString sets a string HiGHS option by name.
func (m *Model) SetOptionString(name, value string) error {
	cname, err := validateOptionName(name)
	if err != nil {
		return err
	}
	cval, err := abi.CString(value)
	if err != nil {
		return fmt.Errorf("%w: option %q value: %v", ErrInvalidInput, name, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	rc := m.api.SetStringOptionValue(m.handle, &cname[0], &cval[0])
	runtime.KeepAlive(cname)
	runtime.KeepAlive(cval)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: SetStringOptionValue(%q) failed", ErrNativeCall, name)
	}
	return nil
}

// SetOptionValue sets any HiGHS option by parsing value according to the
// option's declared OptionType (bool, int, float64, or string).
//
// This avoids HiGHS's deprecated C Highs_setOptionValue entry point while
// supporting convenient string-based configuration from CLI flags or config files.
func (m *Model) SetOptionValue(name, value string) error {
	ot, err := m.OptionType(name)
	if err != nil {
		return err
	}
	switch ot {
	case OptionTypeBool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%w: option %q expects bool, got %q", ErrInvalidInput, name, value)
		}
		return m.SetOptionBool(name, b)
	case OptionTypeInt:
		v, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("%w: option %q expects int, got %q", ErrInvalidInput, name, value)
		}
		return m.SetOptionInt(name, v)
	case OptionTypeDouble:
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return fmt.Errorf("%w: option %q expects float, got %q", ErrInvalidInput, name, value)
		}
		return m.SetOptionFloat(name, v)
	case OptionTypeString:
		return m.SetOptionString(name, value)
	default:
		return fmt.Errorf("%w: unknown option type for %q", ErrNativeCall, name)
	}
}

// GetOptionBool reads a boolean HiGHS option by name.
func (m *Model) GetOptionBool(name string) (bool, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false, ErrClosed
	}

	var out abi.HighsInt
	rc := m.api.GetBoolOptionValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return false, fmt.Errorf("%w: GetBoolOptionValue(%q) failed", ErrNativeCall, name)
	}
	return out != 0, nil
}

// GetOptionInt reads an integer HiGHS option by name.
func (m *Model) GetOptionInt(name string) (int, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var out abi.HighsInt
	rc := m.api.GetIntOptionValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: GetIntOptionValue(%q) failed", ErrNativeCall, name)
	}
	return int(out), nil
}

// GetOptionFloat reads a floating-point HiGHS option by name.
func (m *Model) GetOptionFloat(name string) (float64, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}

	var out float64
	rc := m.api.GetDoubleOptionValue(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return 0, fmt.Errorf("%w: GetDoubleOptionValue(%q) failed", ErrNativeCall, name)
	}
	return out, nil
}

// GetOptionString reads a string HiGHS option by name.
func (m *Model) GetOptionString(name string) (string, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return "", err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}

	buf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetStringOptionValue(m.handle, &cname[0], &buf[0])
	runtime.KeepAlive(cname)
	runtime.KeepAlive(buf)
	if rc == abi.StatusError {
		return "", fmt.Errorf("%w: GetStringOptionValue(%q) failed", ErrNativeCall, name)
	}
	return abi.GoStringFromBuffer(buf), nil
}

// ResetOptions resets all solver options on the model back to HiGHS defaults.
func (m *Model) ResetOptions() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.ResetOptions(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_resetOptions failed", ErrNativeCall)
	}
	m.hasTimeLimit = false
	m.timeLimit = 0
	return nil
}

// NumOptions returns the total number of solver options supported by HiGHS.
func (m *Model) NumOptions() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrClosed
	}
	return int(m.api.GetNumOptions(m.handle)), nil
}

// OptionType returns the value type expected by option name.
func (m *Model) OptionType(name string) (OptionType, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return OptionTypeUnknown, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return OptionTypeUnknown, ErrClosed
	}

	var out abi.HighsInt
	rc := m.api.GetOptionType(m.handle, &cname[0], &out)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return OptionTypeUnknown, fmt.Errorf("%w: Highs_getOptionType(%q) failed", ErrNativeCall, name)
	}
	return optionTypeFromABI(out), nil
}

// BoolOptionValues returns the current and default values of a boolean option.
func (m *Model) BoolOptionValues(name string) (BoolOptionInfo, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return BoolOptionInfo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return BoolOptionInfo{}, ErrClosed
	}

	var cur, def abi.HighsInt
	rc := m.api.GetBoolOptionValues(m.handle, &cname[0], &cur, &def)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return BoolOptionInfo{}, fmt.Errorf("%w: Highs_getBoolOptionValues(%q) failed", ErrNativeCall, name)
	}
	return BoolOptionInfo{
		Current: cur != 0,
		Default: def != 0,
	}, nil
}

// IntOptionValues returns the current, min, max, and default values of an integer option.
func (m *Model) IntOptionValues(name string) (IntOptionInfo, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return IntOptionInfo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return IntOptionInfo{}, ErrClosed
	}

	var cur, minV, maxV, def abi.HighsInt
	rc := m.api.GetIntOptionValues(m.handle, &cname[0], &cur, &minV, &maxV, &def)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return IntOptionInfo{}, fmt.Errorf("%w: Highs_getIntOptionValues(%q) failed", ErrNativeCall, name)
	}
	return IntOptionInfo{
		Current: int(cur),
		Min:     int(minV),
		Max:     int(maxV),
		Default: int(def),
	}, nil
}

// DoubleOptionValues returns the current, min, max, and default values of a float option.
func (m *Model) DoubleOptionValues(name string) (DoubleOptionInfo, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return DoubleOptionInfo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return DoubleOptionInfo{}, ErrClosed
	}

	var cur, minV, maxV, def float64
	rc := m.api.GetDoubleOptionValues(m.handle, &cname[0], &cur, &minV, &maxV, &def)
	runtime.KeepAlive(cname)
	if rc == abi.StatusError {
		return DoubleOptionInfo{}, fmt.Errorf("%w: Highs_getDoubleOptionValues(%q) failed", ErrNativeCall, name)
	}
	return DoubleOptionInfo{
		Current: cur,
		Min:     minV,
		Max:     maxV,
		Default: def,
	}, nil
}

// StringOptionValues returns the current and default values of a string option.
func (m *Model) StringOptionValues(name string) (StringOptionInfo, error) {
	cname, err := validateOptionName(name)
	if err != nil {
		return StringOptionInfo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return StringOptionInfo{}, ErrClosed
	}

	curBuf := make([]byte, abi.MaxStringLength)
	defBuf := make([]byte, abi.MaxStringLength)
	rc := m.api.GetStringOptionValues(m.handle, &cname[0], &curBuf[0], &defBuf[0])
	runtime.KeepAlive(cname)
	runtime.KeepAlive(curBuf)
	runtime.KeepAlive(defBuf)
	if rc == abi.StatusError {
		return StringOptionInfo{}, fmt.Errorf("%w: Highs_getStringOptionValues(%q) failed", ErrNativeCall, name)
	}
	return StringOptionInfo{
		Current: abi.GoStringFromBuffer(curBuf),
		Default: abi.GoStringFromBuffer(defBuf),
	}, nil
}

func validateOptionName(name string) ([]byte, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: empty option name", ErrInvalidInput)
	}
	cstr, err := abi.CString(name)
	if err != nil {
		return nil, fmt.Errorf("%w: option name %q: %v", ErrInvalidInput, name, err)
	}
	return cstr, nil
}
