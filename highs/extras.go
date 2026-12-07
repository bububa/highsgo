package highs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/bububa/highsgo/internal/abi"
)

func expectedExtrasFileName() string {
	switch runtime.GOOS {
	case "darwin":
		return "libhighs_extras.dylib"
	case "linux":
		return "libhighs_extras.so"
	case "windows":
		return "highs_extras.dll"
	default:
		return ""
	}
}

func matchesExtrasFileName(base, want string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(base, want)
	}
	return base == want
}

// InitExtras validates the local path, verifies its SHA-256 checksum in
// constant time against wantSHA256, and initializes HiGHS optional native
// extras (enabling the HiPO interior-point solver via WithSolver("hipo")).
//
// Security and platform invariants:
//   - path must be an absolute path whose symlink-resolved basename matches the
//     platform filename HiGHS opens (libhighs_extras.dylib on macOS,
//     libhighs_extras.so on Linux, highs_extras.dll on Windows).
//   - File and parent directory permissions are verified before calling C.
//   - Highs_initializeExtras is always invoked with search_if_empty=0 so HiGHS
//     never falls back to unverified system directories.
//
// IMPORTANT: HiGHS caches the result of the first extras initialization
// process-wide, and ordinary LP/MIP solves (e.g. default solver="choose") may
// implicitly probe extras on their first run. Always call InitExtras or
// AutoInitExtras (or pass WithHiPOExtras(true) to AutoLoad) immediately after
// loading Library, before the first Model.Solve call in the process.
func (l *Library) InitExtras(path, wantSHA256 string) error {
	if l == nil || l.api == nil {
		return fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}
	if l.api.InitializeExtras == nil {
		return fmt.Errorf("%w: Highs_initializeExtras unavailable", ErrMissingSymbol)
	}

	wantSHA, err := abi.NormalizeSHA256(wantSHA256)
	if err != nil {
		return err
	}

	resolved, err := abi.ValidateLibraryPath(path)
	if err != nil {
		return err
	}

	if wantName := expectedExtrasFileName(); wantName != "" {
		if base := filepath.Base(resolved); !matchesExtrasFileName(base, wantName) {
			return fmt.Errorf("%w: extras filename %q must be %q for %s", ErrInvalidInput, base, wantName, runtime.GOOS)
		}
	}

	gotSHA, err := abi.HashFile(resolved)
	if err != nil {
		return err
	}
	if !abi.ChecksumsEqual(gotSHA, wantSHA) {
		return fmt.Errorf("%w: %q has sha256 %s, want %s", ErrChecksumMismatch, resolved, gotSHA, wantSHA)
	}

	dir := filepath.Dir(resolved)
	cdir, err := abi.CString(dir)
	if err != nil {
		return fmt.Errorf("%w: extras directory %q: %v", ErrUnsafeLibraryPath, dir, err)
	}
	rc := l.api.InitializeExtras(&cdir[0], 0)
	runtime.KeepAlive(cdir)
	if rc == abi.StatusError {
		return fmt.Errorf("%w: Highs_initializeExtras(%q) failed", ErrNativeCall, dir)
	}
	return nil
}

// AutoInitExtras locates a SHA-256-verified libhighs_extras shared library on
// disk or, if not found and download is enabled, downloads and verifies the
// pinned official Highs.Native.Extras archive (Apache-2.0 AND BSD-3-Clause)
// into downloadPath before calling InitExtras.
//
// When downloadPath is empty, os.UserCacheDir()/highsgo is used.
func (l *Library) AutoInitExtras(ctx context.Context, downloadPath string, opts ...AutoLoadOption) error {
	if l == nil || l.api == nil {
		return fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}
	var cfg autoLoadConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return l.autoInitExtrasWithConfig(ctx, downloadPath, &cfg, abi.CurrentExtrasArtifact)
}

func (l *Library) autoInitExtrasWithConfig(
	ctx context.Context,
	downloadPath string,
	cfg *autoLoadConfig,
	artifactFn func() (abi.Artifact, error),
) error {
	if ctx == nil {
		return fmt.Errorf("%w: context must not be nil", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if l == nil || l.api == nil {
		return fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}

	art, err := artifactFn()
	if err != nil {
		return err
	}

	wantSHA := art.SHA256
	if cfg.hasExtrasExpectedSHA256 {
		wantSHA, err = abi.NormalizeSHA256(cfg.extrasExpectedSHA256Raw)
		if err != nil {
			return err
		}
	} else if cfg.hasExpectedSHA256 {
		wantSHA, err = abi.NormalizeSHA256(cfg.expectedSHA256Raw)
		if err != nil {
			return err
		}
	} else {
		wantSHA, err = abi.NormalizeSHA256(wantSHA)
		if err != nil {
			return err
		}
	}

	cacheBase, err := resolveDownloadBase(downloadPath)
	if err != nil && !cfg.disableDownload {
		return err
	}
	versionedCacheDir := ""
	if cacheBase != "" {
		versionedCacheDir = filepath.Join(cacheBase, "highs-"+abi.PinnedVersion)
	}

	// Include the loaded libhighs directory as a high-priority local search path
	// so co-located libhighs + libhighs_extras deployments work out of the box.
	searchCfg := *cfg
	if l.path != "" {
		libDir := filepath.Dir(l.path)
		searchCfg.searchPaths = append(append([]string(nil), cfg.searchPaths...), libDir)
	}
	candidates := buildCandidatePaths(&searchCfg, art, cacheBase, versionedCacheDir)

	seen := make(map[string]struct{}, len(candidates))
	var lastRejectErr error

	for _, cand := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		rejectErr, ok := tryExtrasCandidate(cand, wantSHA, seen, l.InitExtras)
		if ok {
			return nil
		}
		if rejectErr != nil {
			lastRejectErr = rejectErr
		}
	}

	if cfg.disableDownload {
		if lastRejectErr != nil {
			return fmt.Errorf("%w: no verified libhighs_extras found (last candidate rejected: %w)", ErrLibraryNotFound, lastRejectErr)
		}
		return fmt.Errorf("%w: no verified libhighs_extras found and download is disabled", ErrLibraryNotFound)
	}

	if versionedCacheDir == "" {
		return fmt.Errorf("%w: cannot determine cache directory for extras download", ErrLibraryNotFound)
	}

	return downloadAndInitExtras(ctx, versionedCacheDir, art, wantSHA, cfg, l.InitExtras)
}

func tryExtrasCandidate(
	candidate string,
	wantSHA string,
	seen map[string]struct{},
	initFn func(path, wantSHA256 string) error,
) (error, bool) {
	absPath, err := filepath.Abs(candidate)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsafeLibraryPath, err), false
	}
	if _, err := os.Lstat(absPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false
		}
		return err, false
	}

	resolved, err := abi.ValidateLibraryPath(absPath)
	if err != nil {
		return err, false
	}
	if _, dup := seen[resolved]; dup {
		return nil, false
	}
	seen[resolved] = struct{}{}

	gotSHA, err := abi.HashFile(resolved)
	if err != nil {
		return err, false
	}
	if !abi.ChecksumsEqual(gotSHA, wantSHA) {
		return fmt.Errorf("%w: %q has sha256 %s, want %s", ErrChecksumMismatch, resolved, gotSHA, wantSHA), false
	}

	if err := initFn(resolved, wantSHA); err != nil {
		return err, false
	}
	return nil, true
}

func downloadAndInitExtras(
	ctx context.Context,
	versionedCacheDir string,
	art abi.Artifact,
	wantSHA string,
	cfg *autoLoadConfig,
	initFn func(path, wantSHA256 string) error,
) error {
	autoLoadDownloadMu.Lock()
	defer autoLoadDownloadMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	targetPath := filepath.Join(versionedCacheDir, art.LibraryFileName)
	if resolved, err := abi.ValidateLibraryPath(targetPath); err == nil {
		if gotSHA, err := abi.HashFile(resolved); err == nil && abi.ChecksumsEqual(gotSHA, wantSHA) {
			return initFn(resolved, wantSHA)
		}
	}

	if err := ensurePrivateDir(versionedCacheDir); err != nil {
		return err
	}

	archiveURL := abi.ExtrasDownloadURL(cfg.extrasDownloadBaseURL)
	tmpArchive, err := downloadArchiveToTemp(ctx, cfg.httpClient, archiveURL, versionedCacheDir)
	if err != nil {
		return err
	}
	defer os.Remove(tmpArchive)

	tmpLib, err := extractAndVerifyFromZip(tmpArchive, art.ArchiveEntry, versionedCacheDir, wantSHA)
	if err != nil {
		return err
	}
	defer func() {
		if tmpLib != "" {
			_ = os.Remove(tmpLib)
		}
	}()

	if err := atomicReplaceFile(tmpLib, targetPath); err != nil {
		return err
	}
	tmpLib = ""

	return initFn(targetPath, wantSHA)
}
