package highs

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/bububa/highsgo/internal/abi"
)

const maxDownloadBytes int64 = 256 << 20 // 256 MiB

// autoLoadDownloadMu serializes download and extraction operations across
// goroutines so concurrent AutoLoad calls do not race on the cache directory.
var autoLoadDownloadMu sync.Mutex

// AutoLoadOption configures AutoLoad discovery, verification, and download behavior.
type AutoLoadOption func(*autoLoadConfig)

type autoLoadConfig struct {
	httpClient              *http.Client
	downloadBaseURL         string
	extrasDownloadBaseURL   string
	searchPaths             []string
	skipSystemPaths         bool
	disableDownload         bool
	hasExpectedSHA256       bool
	expectedSHA256Raw       string
	hasExtrasExpectedSHA256 bool
	extrasExpectedSHA256Raw string
	enableHiPOExtras        bool
}

// WithHTTPClient configures the HTTP client used when downloading the pinned
// libhighs archive.
func WithHTTPClient(client *http.Client) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.httpClient = client
	}
}

// WithDownloadBaseURL overrides the base URL used to download the pinned NuGet
// Highs.Native archive (for mirrors or tests).
func WithDownloadBaseURL(baseURL string) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.downloadBaseURL = baseURL
	}
}

// WithSearchPaths prepends explicit library files or directories to search
// before cache and system directories.
func WithSearchPaths(paths ...string) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.searchPaths = append(cfg.searchPaths, paths...)
	}
}

// WithSkipSystemPaths disables searching the executable directory, dynamic
// loader environment variables, and OS standard library directories.
func WithSkipSystemPaths(skip bool) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.skipSystemPaths = skip
	}
}

// WithDisableDownload prevents AutoLoad from downloading libhighs over the
// network if no verified local library is found.
func WithDisableDownload(disable bool) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.disableDownload = disable
	}
}

// WithExpectedSHA256 overrides the expected SHA-256 digest of the shared library.
// Verification cannot be disabled; an empty or invalid hex digest returns
// ErrChecksumMismatch.
func WithExpectedSHA256(hexDigest string) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.hasExpectedSHA256 = true
		cfg.expectedSHA256Raw = hexDigest
	}
}

// WithHiPOExtras opts in to discovering or downloading and initializing the
// official Highs.Native.Extras plugin (enabling the HiPO interior-point solver)
// immediately after AutoLoad loads libhighs.
//
// HiPO extras are strictly opt-in (disabled by default) because the upstream
// Highs.Native.Extras package includes third-party dependencies licensed under
// Apache-2.0 AND BSD-3-Clause (unlike MIT-licensed Highs.Native).
func WithHiPOExtras(enable bool) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.enableHiPOExtras = enable
	}
}

// WithExtrasDownloadBaseURL overrides the base URL used to download the pinned
// NuGet Highs.Native.Extras archive (for mirrors or tests).
func WithExtrasDownloadBaseURL(baseURL string) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.extrasDownloadBaseURL = baseURL
	}
}

// WithExtrasExpectedSHA256 overrides the expected SHA-256 digest of the
// libhighs_extras shared library. Verification cannot be disabled; an empty or
// invalid hex digest returns ErrChecksumMismatch.
func WithExtrasExpectedSHA256(hexDigest string) AutoLoadOption {
	return func(cfg *autoLoadConfig) {
		cfg.hasExtrasExpectedSHA256 = true
		cfg.extrasExpectedSHA256Raw = hexDigest
	}
}

type autoLoadDeps struct {
	artifact       func() (abi.Artifact, error)
	extrasArtifact func() (abi.Artifact, error)
	load           func(path, wantSHA256 string) (*Library, error)
}

var defaultAutoLoadDeps = autoLoadDeps{
	artifact:       abi.CurrentArtifact,
	extrasArtifact: abi.CurrentExtrasArtifact,
	load:           Load,
}

// AutoLoad locates a SHA-256-verified libhighs shared library on disk or, if
// not found and download is enabled, downloads and verifies the pinned official
// Highs.Native archive into downloadPath before loading it.
//
// When downloadPath is empty, os.UserCacheDir()/highsgo is used.
//
// To fail closed on a specific local library file without searching system
// directories or downloading, pass:
//
//	highs.AutoLoad(ctx, "",
//	    highs.WithSearchPaths(explicitPath),
//	    highs.WithSkipSystemPaths(true),
//	    highs.WithDisableDownload(true),
//	)
func AutoLoad(ctx context.Context, downloadPath string, opts ...AutoLoadOption) (*Library, error) {
	return autoLoadWithDeps(ctx, downloadPath, defaultAutoLoadDeps, opts...)
}

func autoLoadWithDeps(ctx context.Context, downloadPath string, deps autoLoadDeps, opts ...AutoLoadOption) (*Library, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context must not be nil", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var cfg autoLoadConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	art, err := deps.artifact()
	if err != nil {
		return nil, err
	}

	wantSHA := art.SHA256
	if cfg.hasExpectedSHA256 {
		wantSHA, err = abi.NormalizeSHA256(cfg.expectedSHA256Raw)
		if err != nil {
			return nil, err
		}
	} else {
		wantSHA, err = abi.NormalizeSHA256(wantSHA)
		if err != nil {
			return nil, err
		}
	}

	cacheBase, err := resolveDownloadBase(downloadPath)
	if err != nil && !cfg.disableDownload {
		return nil, err
	}
	versionedCacheDir := ""
	if cacheBase != "" {
		versionedCacheDir = filepath.Join(cacheBase, "highs-"+abi.PinnedVersion)
	}

	candidates := buildCandidatePaths(&cfg, art, cacheBase, versionedCacheDir)

	seen := make(map[string]struct{}, len(candidates))
	var lastRejectErr error

	for _, cand := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lib, rejectErr, ok := tryCandidate(cand, wantSHA, seen, deps.load)
		if ok {
			if err := maybeInitExtrasAfterAutoLoad(ctx, lib, downloadPath, &cfg, deps); err != nil {
				return nil, err
			}
			return lib, nil
		}
		if rejectErr != nil {
			lastRejectErr = rejectErr
		}
	}

	if cfg.disableDownload {
		if lastRejectErr != nil {
			return nil, fmt.Errorf("%w: no verified libhighs found (last candidate rejected: %w)", ErrLibraryNotFound, lastRejectErr)
		}
		return nil, fmt.Errorf("%w: no verified libhighs found and download is disabled", ErrLibraryNotFound)
	}

	if versionedCacheDir == "" {
		return nil, fmt.Errorf("%w: cannot determine cache directory for download", ErrLibraryNotFound)
	}

	lib, err := downloadAndLoad(ctx, versionedCacheDir, art, wantSHA, &cfg, deps.load)
	if err != nil {
		return nil, err
	}
	if err := maybeInitExtrasAfterAutoLoad(ctx, lib, downloadPath, &cfg, deps); err != nil {
		return nil, err
	}
	return lib, nil
}

func maybeInitExtrasAfterAutoLoad(ctx context.Context, lib *Library, downloadPath string, cfg *autoLoadConfig, deps autoLoadDeps) error {
	if !cfg.enableHiPOExtras {
		return nil
	}
	extrasCfg := autoLoadConfig{
		httpClient:              cfg.httpClient,
		extrasDownloadBaseURL:   cfg.extrasDownloadBaseURL,
		searchPaths:             cfg.searchPaths,
		skipSystemPaths:         cfg.skipSystemPaths,
		disableDownload:         cfg.disableDownload,
		hasExtrasExpectedSHA256: cfg.hasExtrasExpectedSHA256,
		extrasExpectedSHA256Raw: cfg.extrasExpectedSHA256Raw,
	}
	extrasArtFn := deps.extrasArtifact
	if extrasArtFn == nil {
		extrasArtFn = abi.CurrentExtrasArtifact
	}
	return lib.autoInitExtrasWithConfig(ctx, downloadPath, &extrasCfg, extrasArtFn)
}

func resolveDownloadBase(downloadPath string) (string, error) {
	if downloadPath != "" {
		abs, err := filepath.Abs(downloadPath)
		if err != nil {
			return "", fmt.Errorf("%w: resolve download path %q: %v", ErrUnsafeLibraryPath, downloadPath, err)
		}
		return abs, nil
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("highs: determine user cache directory: %w", err)
	}
	return filepath.Join(cacheDir, "highsgo"), nil
}

func buildCandidatePaths(cfg *autoLoadConfig, art abi.Artifact, cacheBase, versionedCacheDir string) []string {
	var out []string
	appendEntry := func(entry string) {
		if entry == "" {
			return
		}
		info, err := os.Stat(entry)
		if err == nil && !info.IsDir() {
			out = append(out, entry)
			return
		}
		// Directory (or non-existent path): try each platform candidate filename inside it,
		// plus keep the raw path if it looks like a concrete file (e.g., broken symlink).
		if err != nil {
			if _, lerr := os.Lstat(entry); lerr == nil {
				out = append(out, entry)
				return
			}
		}
		for _, name := range art.CandidateFileNames {
			out = append(out, filepath.Join(entry, name))
		}
	}

	// 1. Explicit search paths.
	for _, p := range cfg.searchPaths {
		appendEntry(p)
	}

	// 2. Versioned cache directory, then base downloadPath.
	if versionedCacheDir != "" {
		for _, name := range art.CandidateFileNames {
			out = append(out, filepath.Join(versionedCacheDir, name))
		}
	}
	if cacheBase != "" {
		for _, name := range art.CandidateFileNames {
			out = append(out, filepath.Join(cacheBase, name))
		}
	}

	// 3. Executable directory, env dirs, and OS standard library dirs.
	if !cfg.skipSystemPaths {
		if exe, err := os.Executable(); err == nil {
			exeDir := filepath.Dir(exe)
			for _, name := range art.CandidateFileNames {
				out = append(out, filepath.Join(exeDir, name))
			}
		}
		for _, dir := range platformEnvLibraryDirs() {
			if dir == "" {
				continue
			}
			for _, name := range art.CandidateFileNames {
				out = append(out, filepath.Join(dir, name))
			}
		}
		for _, dir := range platformSystemLibraryDirs() {
			for _, name := range art.CandidateFileNames {
				out = append(out, filepath.Join(dir, name))
			}
		}
	}

	return out
}

func tryCandidate(
	candidate string,
	wantSHA string,
	seen map[string]struct{},
	loadFn func(path, wantSHA256 string) (*Library, error),
) (*Library, error, bool) {
	absPath, err := filepath.Abs(candidate)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsafeLibraryPath, err), false
	}

	if _, err := os.Lstat(absPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, false
		}
		return nil, err, false
	}

	resolved, err := abi.ValidateLibraryPath(absPath)
	if err != nil {
		return nil, err, false
	}

	if _, dup := seen[resolved]; dup {
		return nil, nil, false
	}
	seen[resolved] = struct{}{}

	gotSHA, err := abi.HashFile(resolved)
	if err != nil {
		return nil, err, false
	}
	if !abi.ChecksumsEqual(gotSHA, wantSHA) {
		return nil, fmt.Errorf("%w: %q has sha256 %s, want %s", ErrChecksumMismatch, resolved, gotSHA, wantSHA), false
	}

	lib, err := loadFn(resolved, wantSHA)
	if err != nil {
		return nil, err, false
	}
	return lib, nil, true
}

func downloadAndLoad(
	ctx context.Context,
	versionedCacheDir string,
	art abi.Artifact,
	wantSHA string,
	cfg *autoLoadConfig,
	loadFn func(path, wantSHA256 string) (*Library, error),
) (*Library, error) {
	autoLoadDownloadMu.Lock()
	defer autoLoadDownloadMu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	targetPath := filepath.Join(versionedCacheDir, art.LibraryFileName)

	// Re-check target after acquiring mutex in case another goroutine finished installing it.
	if resolved, err := abi.ValidateLibraryPath(targetPath); err == nil {
		if gotSHA, err := abi.HashFile(resolved); err == nil && abi.ChecksumsEqual(gotSHA, wantSHA) {
			return loadFn(resolved, wantSHA)
		}
	}

	if err := ensurePrivateDir(versionedCacheDir); err != nil {
		return nil, err
	}

	archiveURL := abi.DownloadURL(cfg.downloadBaseURL)
	tmpArchive, err := downloadArchiveToTemp(ctx, cfg.httpClient, archiveURL, versionedCacheDir)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmpArchive)

	tmpLib, err := extractAndVerifyFromZip(tmpArchive, art.ArchiveEntry, versionedCacheDir, wantSHA)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tmpLib != "" {
			_ = os.Remove(tmpLib)
		}
	}()

	if err := atomicReplaceFile(tmpLib, targetPath); err != nil {
		return nil, err
	}
	tmpLib = "" // ownership transferred to targetPath

	return loadFn(targetPath, wantSHA)
}

func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("highs: create cache dir %q: %w", dir, err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("highs: set permissions on cache dir %q: %w", dir, err)
		}
	}
	return nil
}

func downloadArchiveToTemp(ctx context.Context, client *http.Client, url, dir string) (string, error) {
	if client == nil {
		client = &http.Client{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("highs: build download request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("highs: download %q: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("highs: download %q returned HTTP %d", url, resp.StatusCode)
	}

	f, err := os.CreateTemp(dir, ".highs-archive-*.nupkg.tmp")
	if err != nil {
		return "", fmt.Errorf("highs: create temp archive file: %w", err)
	}
	tmpPath := f.Name()

	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxDownloadBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: read download body: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: close temp archive: %w", closeErr)
	}
	if n > maxDownloadBytes {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: downloaded archive exceeds %d byte cap", maxDownloadBytes)
	}
	return tmpPath, nil
}

func extractAndVerifyFromZip(archivePath, entryName, dir, wantSHA string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("highs: open zip archive: %w", err)
	}
	defer zr.Close()

	var target *zip.File
	for _, f := range zr.File {
		if f.Name == entryName {
			target = f
			break
		}
	}
	if target == nil {
		return "", fmt.Errorf("%w: archive missing entry %q", ErrLibraryNotFound, entryName)
	}

	rc, err := target.Open()
	if err != nil {
		return "", fmt.Errorf("highs: open zip entry %q: %w", entryName, err)
	}
	defer rc.Close()

	outFile, err := os.CreateTemp(dir, ".libhighs-*.tmp")
	if err != nil {
		return "", fmt.Errorf("highs: create temp library file: %w", err)
	}
	tmpPath := outFile.Name()

	if runtime.GOOS != "windows" {
		if err := outFile.Chmod(0o600); err != nil {
			_ = outFile.Close()
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("highs: chmod temp library: %w", err)
		}
	}

	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(outFile, hasher), io.LimitReader(rc, maxDownloadBytes+1))
	closeErr := outFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: extract %q: %w", entryName, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: close temp library: %w", closeErr)
	}
	if n > maxDownloadBytes {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("highs: extracted library exceeds %d byte cap", maxDownloadBytes)
	}

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !abi.ChecksumsEqual(gotSHA, wantSHA) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("%w: extracted %q has sha256 %s, want %s", ErrChecksumMismatch, entryName, gotSHA, wantSHA)
	}

	return tmpPath, nil
}

func atomicReplaceFile(src, dst string) error {
	if runtime.GOOS == "windows" {
		_ = os.Remove(dst)
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("highs: install library to %q: %w", dst, err)
	}
	return nil
}
