package highs

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/bububa/highsgo/internal/abi"
)

// SetSolution supplies an initial primal and/or dual solution to warm-start
// subsequent solves (for example, feeding an incumbent solution into a MILP or
// starting an LP). Any nil slice in in is omitted (passed as NULL to HiGHS).
func (m *Model) SetSolution(in SolutionInput) error {
	if in.ColValues == nil && in.RowValues == nil && in.ColDuals == nil && in.RowDuals == nil {
		return fmt.Errorf("%w: SetSolution requires at least one non-nil slice", ErrInvalidInput)
	}
	for i, v := range in.ColValues {
		if err := validateFinite(v, fmt.Sprintf("ColValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.RowValues {
		if err := validateFinite(v, fmt.Sprintf("RowValues[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.ColDuals {
		if err := validateFinite(v, fmt.Sprintf("ColDuals[%d]", i)); err != nil {
			return err
		}
	}
	for i, v := range in.RowDuals {
		if err := validateFinite(v, fmt.Sprintf("RowDuals[%d]", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	if in.ColValues != nil && len(in.ColValues) != numCol {
		return fmt.Errorf("%w: ColValues length (%d) must equal numCol (%d)", ErrInvalidInput, len(in.ColValues), numCol)
	}
	if in.RowValues != nil && len(in.RowValues) != numRow {
		return fmt.Errorf("%w: RowValues length (%d) must equal numRow (%d)", ErrInvalidInput, len(in.RowValues), numRow)
	}
	if in.ColDuals != nil && len(in.ColDuals) != numCol {
		return fmt.Errorf("%w: ColDuals length (%d) must equal numCol (%d)", ErrInvalidInput, len(in.ColDuals), numCol)
	}
	if in.RowDuals != nil && len(in.RowDuals) != numRow {
		return fmt.Errorf("%w: RowDuals length (%d) must equal numRow (%d)", ErrInvalidInput, len(in.RowDuals), numRow)
	}

	var colVal, rowVal, colDual, rowDual []float64
	if len(in.ColValues) > 0 {
		colVal = append([]float64(nil), in.ColValues...)
	}
	if len(in.RowValues) > 0 {
		rowVal = append([]float64(nil), in.RowValues...)
	}
	if len(in.ColDuals) > 0 {
		colDual = append([]float64(nil), in.ColDuals...)
	}
	if len(in.RowDuals) > 0 {
		rowDual = append([]float64(nil), in.RowDuals...)
	}

	// Note: Highs_setSolution expects (col_value, row_value, col_dual, row_dual).
	rc := m.api.SetSolution(
		m.handle,
		float64SlicePtr(colVal),
		float64SlicePtr(rowVal),
		float64SlicePtr(colDual),
		float64SlicePtr(rowDual),
	)
	runtime.KeepAlive(colVal)
	runtime.KeepAlive(rowVal)
	runtime.KeepAlive(colDual)
	runtime.KeepAlive(rowDual)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setSolution failed", ErrNativeCall)
	}
	return nil
}

// SetSparseSolution supplies a partial primal warm-start solution for a subset
// of variables. HiGHS attempts to repair/complete unspecified variables when
// solving a MIP. Duplicate variables in entries return ErrInvalidInput.
func (m *Model) SetSparseSolution(entries ...VarValue) error {
	if len(entries) > math.MaxInt32 {
		return fmt.Errorf("%w: too many sparse solution entries (%d)", ErrInvalidInput, len(entries))
	}
	for i, e := range entries {
		if err := validateFinite(e.Value, fmt.Sprintf("entries[%d].Value", i)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if len(entries) == 0 {
		return nil
	}

	numCol := m.api.GetNumCol(m.handle)
	seen := make(map[Var]struct{}, len(entries))
	indices := make([]abi.HighsInt, len(entries))
	values := make([]float64, len(entries))
	for i, e := range entries {
		if e.Var < 0 || abi.HighsInt(e.Var) >= numCol {
			return fmt.Errorf("%w: variable index %d out of range [0, %d)", ErrInvalidInput, e.Var, numCol)
		}
		if _, dup := seen[e.Var]; dup {
			return fmt.Errorf("%w: duplicate variable %d in SetSparseSolution", ErrInvalidInput, e.Var)
		}
		seen[e.Var] = struct{}{}
		indices[i] = abi.HighsInt(e.Var)
		values[i] = e.Value
	}

	rc := m.api.SetSparseSolution(m.handle, abi.HighsInt(len(entries)), &indices[0], &values[0])
	runtime.KeepAlive(indices)
	runtime.KeepAlive(values)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setSparseSolution failed", ErrNativeCall)
	}
	return nil
}

// Basis returns a Go-owned copy of the current LP simplex basis.
// If no valid basis exists (for example, before solving or on an infeasible
// model), Basis returns an error wrapping ErrNativeCall.
func (m *Model) Basis() (*Basis, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	colBuf := make([]abi.HighsInt, numCol)
	rowBuf := make([]abi.HighsInt, numRow)

	rc := m.api.GetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getBasis failed (no valid basis available)", ErrNativeCall)
	}

	colStatus := make([]BasisStatus, numCol)
	for i, st := range colBuf {
		colStatus[i] = basisStatusFromABI(st)
	}
	rowStatus := make([]BasisStatus, numRow)
	for i, st := range rowBuf {
		rowStatus[i] = basisStatusFromABI(st)
	}

	return &Basis{
		ColStatus: colStatus,
		RowStatus: rowStatus,
	}, nil
}

// SetBasis installs a simplex basis to warm-start a subsequent LP solve.
func (m *Model) SetBasis(b *Basis) error {
	if b == nil {
		return fmt.Errorf("%w: nil Basis", ErrInvalidInput)
	}

	colBuf := make([]abi.HighsInt, len(b.ColStatus))
	for i, st := range b.ColStatus {
		v, ok := st.toABI()
		if !ok {
			return fmt.Errorf("%w: ColStatus[%d] invalid BasisStatus %v", ErrInvalidInput, i, st)
		}
		colBuf[i] = v
	}
	rowBuf := make([]abi.HighsInt, len(b.RowStatus))
	for i, st := range b.RowStatus {
		v, ok := st.toABI()
		if !ok {
			return fmt.Errorf("%w: RowStatus[%d] invalid BasisStatus %v", ErrInvalidInput, i, st)
		}
		rowBuf[i] = v
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	if len(colBuf) != numCol {
		return fmt.Errorf("%w: ColStatus length (%d) must equal numCol (%d)", ErrInvalidInput, len(colBuf), numCol)
	}
	if len(rowBuf) != numRow {
		return fmt.Errorf("%w: RowStatus length (%d) must equal numRow (%d)", ErrInvalidInput, len(rowBuf), numRow)
	}

	rc := m.api.SetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setBasis failed", ErrNativeCall)
	}
	return nil
}

// SetLogicalBasis resets the model to a logical (all-slack) starting basis.
func (m *Model) SetLogicalBasis() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if rc := m.api.SetLogicalBasis(m.handle); rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setLogicalBasis failed", ErrNativeCall)
	}
	return nil
}

const (
	highsBasisFileMagic   = "HiGHS_basis_file"
	highsBasisFileVersion = "v2"
)

type basisFileSnapshot struct {
	colNames  []string
	colStatus []abi.HighsInt
	rowNames  []string
	rowStatus []abi.HighsInt
}

type parsedBasisEntry struct {
	name   string
	status abi.HighsInt
}

type parsedBasisFile struct {
	cols []parsedBasisEntry
	rows []parsedBasisEntry
}

// WriteBasis writes the current simplex basis to path in the official HiGHS v2
// basis file format (interoperable with HiGHS CLI/C++/highspy readBasis and
// the read_basis_file option).
//
// Returns an error wrapping ErrNativeCall if no valid basis exists, without
// creating or truncating path.
func (m *Model) WriteBasis(path string) error {
	if _, err := validateNonEmptyCString(path, "basis path"); err != nil {
		return err
	}
	snap, err := m.snapshotBasisWithNames()
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("highs: create basis file %q: %w", path, err)
	}
	writeErr := writeBasisSnapshot(f, snap)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return fmt.Errorf("highs: close basis file %q: %w", path, closeErr)
	}
	return nil
}

// WriteBasisTo writes the current simplex basis to w in the official HiGHS v2
// basis file format.
func (m *Model) WriteBasisTo(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidInput)
	}
	snap, err := m.snapshotBasisWithNames()
	if err != nil {
		return err
	}
	return writeBasisSnapshot(w, snap)
}

func (m *Model) snapshotBasisWithNames() (*basisFileSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))

	colBuf := make([]abi.HighsInt, numCol)
	rowBuf := make([]abi.HighsInt, numRow)
	rc := m.api.GetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return nil, fmt.Errorf("%w: Highs_getBasis failed (no valid basis available)", ErrNativeCall)
	}

	colNames := make([]string, numCol)
	nameBuf := make([]byte, abi.MaxStringLength)
	for i := 0; i < numCol; i++ {
		var name string
		if m.api.GetColName != nil && m.api.GetColName(m.handle, abi.HighsInt(i), &nameBuf[0]) != abi.StatusError {
			name = normalizeBasisTokenName(abi.GoStringFromBuffer(nameBuf))
		}
		if name == "" {
			name = fmt.Sprintf("C%d", i)
		}
		colNames[i] = name
	}

	rowNames := make([]string, numRow)
	for i := 0; i < numRow; i++ {
		var name string
		if m.api.GetRowName != nil && m.api.GetRowName(m.handle, abi.HighsInt(i), &nameBuf[0]) != abi.StatusError {
			name = normalizeBasisTokenName(abi.GoStringFromBuffer(nameBuf))
		}
		if name == "" {
			name = fmt.Sprintf("R%d", i)
		}
		rowNames[i] = name
	}
	runtime.KeepAlive(nameBuf)

	return &basisFileSnapshot{
		colNames:  colNames,
		colStatus: colBuf,
		rowNames:  rowNames,
		rowStatus: rowBuf,
	}, nil
}

func normalizeBasisTokenName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return '_'
		}
		return r
	}, s)
}

func writeBasisSnapshot(w io.Writer, snap *basisFileSnapshot) error {
	bw := bufio.NewWriter(w)
	if _, err := fmt.Fprintf(bw, "%s %s\nValid\n# Columns %d\n", highsBasisFileMagic, highsBasisFileVersion, len(snap.colStatus)); err != nil {
		return fmt.Errorf("highs: write basis header: %w", err)
	}
	for i, st := range snap.colStatus {
		if _, err := fmt.Fprintf(bw, "%s %d\n", snap.colNames[i], st); err != nil {
			return fmt.Errorf("highs: write basis column %d: %w", i, err)
		}
	}
	if _, err := fmt.Fprintf(bw, "# Rows %d\n", len(snap.rowStatus)); err != nil {
		return fmt.Errorf("highs: write basis rows header: %w", err)
	}
	for i, st := range snap.rowStatus {
		if _, err := fmt.Fprintf(bw, "%s %d\n", snap.rowNames[i], st); err != nil {
			return fmt.Errorf("highs: write basis row %d: %w", i, err)
		}
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("highs: flush basis writer: %w", err)
	}
	return nil
}

// ReadBasis reads an official HiGHS v2 basis file from path and installs it
// into the model to warm-start subsequent LP solves.
//
// When all variables (or constraints) in the model have unique names, entries
// are matched by name (matching HiGHS C++ readBasis semantics). Otherwise
// entries are applied in positional order.
func (m *Model) ReadBasis(path string) error {
	if _, err := validateNonEmptyCString(path, "basis path"); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("highs: open basis file %q: %w", path, err)
	}
	defer f.Close()
	return m.ReadBasisFrom(f)
}

// ReadBasisFrom reads an official HiGHS v2 basis stream from r and installs it
// into the model.
func (m *Model) ReadBasisFrom(r io.Reader) error {
	if r == nil {
		return fmt.Errorf("%w: nil reader", ErrInvalidInput)
	}
	parsed, err := parseBasisFileV2(r)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}

	numCol := int(m.api.GetNumCol(m.handle))
	numRow := int(m.api.GetNumRow(m.handle))
	if len(parsed.cols) != numCol {
		return fmt.Errorf("%w: basis file has %d columns, model has %d", ErrInvalidInput, len(parsed.cols), numCol)
	}
	if len(parsed.rows) != numRow {
		return fmt.Errorf("%w: basis file has %d rows, model has %d", ErrInvalidInput, len(parsed.rows), numRow)
	}

	colBuf, err := m.mapBasisEntriesLocked(parsed.cols, numCol, "column", m.api.GetColName)
	if err != nil {
		return err
	}
	rowBuf, err := m.mapBasisEntriesLocked(parsed.rows, numRow, "row", m.api.GetRowName)
	if err != nil {
		return err
	}

	rc := m.api.SetBasis(m.handle, int32SlicePtr(colBuf), int32SlicePtr(rowBuf))
	runtime.KeepAlive(colBuf)
	runtime.KeepAlive(rowBuf)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_setBasis failed", ErrNativeCall)
	}
	return nil
}

func parseBasisFileV2(r io.Reader) (*parsedBasisFile, error) {
	sc := bufio.NewScanner(r)
	sc.Split(bufio.ScanWords)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)

	next := func(what string) (string, error) {
		if !sc.Scan() {
			if err := sc.Err(); err != nil {
				return "", fmt.Errorf("highs: read basis %s: %w", what, err)
			}
			return "", fmt.Errorf("%w: unexpected EOF reading basis %s", ErrInvalidInput, what)
		}
		return sc.Text(), nil
	}

	magic, err := next("header magic")
	if err != nil {
		return nil, err
	}
	if magic != highsBasisFileMagic {
		return nil, fmt.Errorf("%w: invalid basis file header %q (want %q)", ErrInvalidInput, magic, highsBasisFileMagic)
	}
	ver, err := next("version")
	if err != nil {
		return nil, err
	}
	if ver != highsBasisFileVersion {
		return nil, fmt.Errorf("%w: unsupported basis file version %q (only %q is supported)", ErrInvalidInput, ver, highsBasisFileVersion)
	}

	validity, err := next("validity")
	if err != nil {
		return nil, err
	}
	if validity == "None" {
		return nil, fmt.Errorf("%w: basis file has status None (no valid basis)", ErrInvalidInput)
	}
	if validity != "Valid" {
		return nil, fmt.Errorf("%w: unexpected basis validity %q (want Valid)", ErrInvalidInput, validity)
	}

	parseSection := func(wantLabel string) ([]parsedBasisEntry, error) {
		hash, err := next(wantLabel + " section marker")
		if err != nil {
			return nil, err
		}
		if hash != "#" {
			return nil, fmt.Errorf("%w: expected '#' before %s section, got %q", ErrInvalidInput, wantLabel, hash)
		}
		label, err := next(wantLabel + " section label")
		if err != nil {
			return nil, err
		}
		if label != wantLabel {
			return nil, fmt.Errorf("%w: expected %q section, got %q", ErrInvalidInput, wantLabel, label)
		}
		countStr, err := next(wantLabel + " count")
		if err != nil {
			return nil, err
		}
		count, err := strconv.Atoi(countStr)
		if err != nil || count < 0 {
			return nil, fmt.Errorf("%w: invalid %s count %q", ErrInvalidInput, wantLabel, countStr)
		}

		entries := make([]parsedBasisEntry, count)
		for i := 0; i < count; i++ {
			name, err := next(fmt.Sprintf("%s[%d] name", wantLabel, i))
			if err != nil {
				return nil, err
			}
			stStr, err := next(fmt.Sprintf("%s[%d] status", wantLabel, i))
			if err != nil {
				return nil, err
			}
			stInt, err := strconv.Atoi(stStr)
			if err != nil || stInt < int(abi.BasisStatusLower) || stInt > int(abi.BasisStatusNonbasic) {
				return nil, fmt.Errorf("%w: invalid basis status %q for %s %q", ErrInvalidInput, stStr, wantLabel, name)
			}
			entries[i] = parsedBasisEntry{
				name:   name,
				status: abi.HighsInt(stInt),
			}
		}
		return entries, nil
	}

	cols, err := parseSection("Columns")
	if err != nil {
		return nil, err
	}
	rows, err := parseSection("Rows")
	if err != nil {
		return nil, err
	}

	return &parsedBasisFile{cols: cols, rows: rows}, nil
}

func (m *Model) mapBasisEntriesLocked(
	entries []parsedBasisEntry,
	count int,
	kind string,
	getName func(uintptr, abi.HighsInt, *byte) abi.HighsInt,
) ([]abi.HighsInt, error) {
	if count == 0 {
		return nil, nil
	}

	// Build a name -> index map if the model has unique non-empty names for all
	// entries of this dimension (matching HiGHS's have_col_names / have_row_names).
	var nameToIdx map[string]int
	hasAllNames := getName != nil
	if hasAllNames {
		nameToIdx = make(map[string]int, count)
		buf := make([]byte, abi.MaxStringLength)
		for i := 0; i < count; i++ {
			if getName(m.handle, abi.HighsInt(i), &buf[0]) == abi.StatusError {
				hasAllNames = false
				break
			}
			name := normalizeBasisTokenName(abi.GoStringFromBuffer(buf))
			if name == "" {
				hasAllNames = false
				break
			}
			if _, dup := nameToIdx[name]; dup {
				hasAllNames = false
				break
			}
			nameToIdx[name] = i
		}
		runtime.KeepAlive(buf)
	}

	out := make([]abi.HighsInt, count)
	if !hasAllNames {
		for i, e := range entries {
			out[i] = e.status
		}
		return out, nil
	}

	seen := make([]bool, count)
	for _, e := range entries {
		idx, ok := nameToIdx[e.name]
		if !ok {
			return nil, fmt.Errorf("%w: basis file %s name %q not found in model", ErrInvalidInput, kind, e.name)
		}
		if seen[idx] {
			return nil, fmt.Errorf("%w: duplicate %s name %q in basis file", ErrInvalidInput, kind, e.name)
		}
		seen[idx] = true
		out[idx] = e.status
	}
	return out, nil
}
