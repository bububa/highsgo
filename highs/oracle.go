package highs

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/bububa/highsgo/internal/abi"
)

// PassHessianOracle attaches a matrix-free quadratic objective Hessian oracle Q
// (for 0.5 * x^T Q x) of dimension dim using HiGHS v1.16.0's Hessian oracle C API.
//
// oracle must implement HessianOracle (Product). It may optionally implement
// HessianEntryOracle and/or HessianColumnOracle for faster direct queries;
// otherwise HiGHS falls back to Product automatically.
//
// The oracle remains registered on the Model until replaced or cleared by
// PassHessianOracle, PassHessian, PassModel, ClearModel, ReleaseMemory, or Close.
func (m *Model) PassHessianOracle(dim int, oracle HessianOracle) error {
	if dim <= 0 || dim > math.MaxInt32 {
		return fmt.Errorf("%w: Hessian oracle dim must be in [1, %d], got %d", ErrInvalidInput, math.MaxInt32, dim)
	}
	if oracle == nil {
		return fmt.Errorf("%w: nil HessianOracle", ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	trampoline := abi.HessianOracleTrampolinePtr()
	if trampoline == 0 {
		return fmt.Errorf("%w: Hessian oracle callbacks unsupported on this platform", ErrUnsupportedPlatform)
	}

	entryOracle, hasEntry := oracle.(HessianEntryOracle)
	colOracle, hasCol := oracle.(HessianColumnOracle)

	handler := func(
		callType abi.HighsInt,
		xNumEntries *abi.HighsInt,
		xIndex *abi.HighsInt,
		xValue *float64,
		hessianXNumEntries *abi.HighsInt,
		hessianXIndex *abi.HighsInt,
		hessianXValue *float64,
	) (ret abi.HighsInt) {
		defer func() {
			if recover() != nil {
				ret = abi.StatusError
			}
		}()

		switch callType {
		case abi.HessianOracleCallTypeProduct:
			// HiGHS probes oracle validity with *xNumEntries == 0.
			if xNumEntries != nil && *xNumEntries == 0 {
				return abi.StatusOK
			}
			if xValue == nil || hessianXValue == nil {
				return abi.StatusError
			}
			x := make([]float64, dim)
			xSrc := unsafe.Slice(xValue, dim)
			if xNumEntries != nil && xIndex != nil {
				k := int(*xNumEntries)
				if k < 0 || k > dim {
					return abi.StatusError
				}
				idxSrc := unsafe.Slice(xIndex, k)
				for _, idx := range idxSrc {
					if idx >= 0 && int(idx) < dim {
						x[idx] = xSrc[idx]
					}
				}
			} else {
				copy(x, xSrc)
			}
			res, err := oracle.Product(x)
			if err != nil || len(res) != dim {
				return abi.StatusError
			}
			copy(unsafe.Slice(hessianXValue, dim), res)
			return abi.StatusOK

		case abi.HessianOracleCallTypeEntry:
			if !hasEntry {
				return 1 // non-zero instructs HiGHS to fall back to Column/Product
			}
			if xIndex == nil || hessianXIndex == nil || hessianXValue == nil {
				return abi.StatusError
			}
			val, err := entryOracle.Entry(int(*xIndex), int(*hessianXIndex))
			if err != nil {
				return 1
			}
			*hessianXValue = val
			return abi.StatusOK

		case abi.HessianOracleCallTypeColumn:
			if !hasCol {
				return 1 // non-zero instructs HiGHS to fall back to Product
			}
			if xIndex == nil || hessianXNumEntries == nil || hessianXIndex == nil || hessianXValue == nil {
				return abi.StatusError
			}
			indices, values, err := colOracle.Column(int(*xIndex))
			if err != nil || len(indices) != len(values) || len(indices) > dim {
				return 1
			}
			*hessianXNumEntries = abi.HighsInt(len(indices))
			if len(indices) > 0 {
				copy(unsafe.Slice(hessianXIndex, dim), indices)
				copy(unsafe.Slice(hessianXValue, dim), values)
			}
			return abi.StatusOK

		default:
			return 1
		}
	}

	token, unregister := abi.RegisterHessianOracle(handler)
	rc := m.api.PassHessianOracle(m.handle, abi.HighsInt(dim), trampoline, token)
	if rc == abi.StatusError {
		unregister()
		return fmt.Errorf("%w: Highs_passHessianOracle failed", ErrNativeCall)
	}

	m.clearHessianOracleLocked()
	m.hessianOracleUnregister = unregister
	return nil
}

// CheckHessianOracle asks HiGHS to self-check the currently registered Hessian
// oracle for consistency across Product, Column, and Entry calls.
func (m *Model) CheckHessianOracle() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.CheckHessianOracle(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_checkHessianOracle failed", ErrNativeCall)
	}
	return nil
}
