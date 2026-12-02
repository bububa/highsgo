package highs

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/highsgo/internal/abi"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func makeMockZip(t *testing.T, entryName string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func makeMockAutoLoadDeps(art abi.Artifact, onLoad func(path, sha string)) autoLoadDeps {
	return autoLoadDeps{
		artifact: func() (abi.Artifact, error) { return art, nil },
		load: func(path, wantSHA256 string) (*Library, error) {
			if onLoad != nil {
				onLoad(path, wantSHA256)
			}
			return &Library{
				api:     newFakeAPI(),
				path:    path,
				version: abi.PinnedVersion,
			}, nil
		},
	}
}

func TestAutoLoadMockExplicitSearchAndDeduplication(t *testing.T) {
	payload := []byte("mock-libhighs-binary-content")
	wantSHA := sha256Hex(payload)
	art := abi.Artifact{
		GOOS:               runtime.GOOS,
		GOARCH:             runtime.GOARCH,
		ArchiveEntry:       "runtimes/test/native/highs.bin",
		LibraryFileName:    "libhighs.bin",
		CandidateFileNames: []string{"libhighs.bin", "highs.bin"},
		SHA256:             wantSHA,
	}

	dir := t.TempDir()
	goodFile := filepath.Join(dir, "libhighs.bin")
	if err := os.WriteFile(goodFile, payload, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	var loadCalls atomic.Int32
	deps := makeMockAutoLoadDeps(art, func(path, sha string) {
		loadCalls.Add(1)
	})

	lib, err := autoLoadWithDeps(
		context.Background(),
		t.TempDir(),
		deps,
		WithSearchPaths(goodFile),
		WithSkipSystemPaths(true),
		WithDisableDownload(true),
	)
	if err != nil {
		t.Fatalf("AutoLoad explicit file: %v", err)
	}
	if loadCalls.Load() != 1 {
		t.Fatalf("loadCalls = %d, want 1", loadCalls.Load())
	}
	if lib.Version() != abi.PinnedVersion {
		t.Fatalf("Version = %q, want %q", lib.Version(), abi.PinnedVersion)
	}

	// Symlink deduplication: mismatched file pointed to by two symlinks should
	// be skipped cleanly, then the next valid candidate is loaded.
	if runtime.GOOS != "windows" {
		badDir := t.TempDir()
		badFile := filepath.Join(badDir, "libhighs.bin")
		if err := os.WriteFile(badFile, []byte("wrong-bytes"), 0o600); err != nil {
			t.Fatalf("WriteFile bad: %v", err)
		}
		link1 := filepath.Join(badDir, "highs.bin")
		if err := os.Symlink(badFile, link1); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		// Search badDir (contains badFile + symlink to badFile), then dir (contains goodFile).
		loadCalls.Store(0)
		lib2, err := autoLoadWithDeps(
			context.Background(),
			t.TempDir(),
			deps,
			WithSearchPaths(badDir, dir),
			WithSkipSystemPaths(true),
			WithDisableDownload(true),
		)
		if err != nil {
			t.Fatalf("AutoLoad skip mismatched symlink + load valid: %v", err)
		}
		if loadCalls.Load() != 1 {
			t.Fatalf("loadCalls = %d, want 1", loadCalls.Load())
		}
		resolvedGood, _ := filepath.EvalSymlinks(goodFile)
		if lib2.Path() != resolvedGood {
			t.Fatalf("loaded path = %q, want %q", lib2.Path(), resolvedGood)
		}
	}
}

func TestAutoLoadMockUnsafePermissionsAndChecksumFailures(t *testing.T) {
	payload := []byte("valid-libhighs")
	wantSHA := sha256Hex(payload)
	art := abi.Artifact{
		GOOS:               runtime.GOOS,
		GOARCH:             runtime.GOARCH,
		ArchiveEntry:       "runtimes/test/native/highs.bin",
		LibraryFileName:    "libhighs.bin",
		CandidateFileNames: []string{"libhighs.bin"},
		SHA256:             wantSHA,
	}
	deps := makeMockAutoLoadDeps(art, nil)

	// Invalid WithExpectedSHA256 must fail closed with ErrChecksumMismatch.
	for _, bad := range []string{"", "not-hex", "abcd"} {
		_, err := autoLoadWithDeps(
			context.Background(),
			t.TempDir(),
			deps,
			WithExpectedSHA256(bad),
			WithSkipSystemPaths(true),
			WithDisableDownload(true),
		)
		if !errors.Is(err, ErrChecksumMismatch) {
			t.Fatalf("WithExpectedSHA256(%q) err = %v, want ErrChecksumMismatch", bad, err)
		}
	}

	// Nil context must return ErrInvalidInput.
	if _, err := autoLoadWithDeps(nil, t.TempDir(), deps); !errors.Is(err, ErrInvalidInput) { //nolint:staticcheck
		t.Fatalf("nil ctx err = %v, want ErrInvalidInput", err)
	}

	// Mismatched candidate with download disabled fails closed.
	dir := t.TempDir()
	wrongPath := filepath.Join(dir, "libhighs.bin")
	if err := os.WriteFile(wrongPath, []byte("corrupted"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	_, err := autoLoadWithDeps(
		context.Background(),
		t.TempDir(),
		deps,
		WithSearchPaths(wrongPath),
		WithSkipSystemPaths(true),
		WithDisableDownload(true),
	)
	if !errors.Is(err, ErrLibraryNotFound) || !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("mismatched file err = %v, want ErrLibraryNotFound + ErrChecksumMismatch", err)
	}

	// Unsafe permissions on Unix must be skipped and fail closed when no valid candidate exists.
	if runtime.GOOS != "windows" {
		unsafeDir := t.TempDir()
		unsafePath := filepath.Join(unsafeDir, "libhighs.bin")
		if err := os.WriteFile(unsafePath, payload, 0o666); err != nil {
			t.Fatalf("WriteFile unsafe: %v", err)
		}
		if err := os.Chmod(unsafePath, 0o666); err != nil {
			t.Fatalf("Chmod: %v", err)
		}
		_, err := autoLoadWithDeps(
			context.Background(),
			t.TempDir(),
			deps,
			WithSearchPaths(unsafePath),
			WithSkipSystemPaths(true),
			WithDisableDownload(true),
		)
		if !errors.Is(err, ErrLibraryNotFound) || !errors.Is(err, ErrUnsafeLibraryPath) {
			t.Fatalf("unsafe perms err = %v, want ErrLibraryNotFound + ErrUnsafeLibraryPath", err)
		}
	}
}

func TestAutoLoadMockHTTPDownloadExtractAndConcurrentDeduplication(t *testing.T) {
	payload := []byte("downloaded-highs-shared-library-bytes")
	wantSHA := sha256Hex(payload)
	entryName := "runtimes/test/native/highs.bin"
	zipBytes := makeMockZip(t, entryName, payload)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// Slight delay to force concurrent goroutines to contend on autoLoadDownloadMu.
		time.Sleep(30 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	art := abi.Artifact{
		GOOS:               runtime.GOOS,
		GOARCH:             runtime.GOARCH,
		ArchiveEntry:       entryName,
		LibraryFileName:    "libhighs.bin",
		CandidateFileNames: []string{"libhighs.bin"},
		SHA256:             wantSHA,
	}
	deps := makeMockAutoLoadDeps(art, nil)
	downloadDir := t.TempDir()

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lib, err := autoLoadWithDeps(
				context.Background(),
				downloadDir,
				deps,
				WithDownloadBaseURL(srv.URL),
				WithHTTPClient(srv.Client()),
				WithSkipSystemPaths(true),
			)
			if err != nil {
				errs <- err
				return
			}
			if lib == nil || lib.Version() != abi.PinnedVersion {
				errs <- errors.New("unexpected nil or mismatched library")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AutoLoad failed: %v", err)
	}

	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP download hits = %d, want 1 (mutex deduplication)", got)
	}

	installedPath := filepath.Join(downloadDir, "highs-"+abi.PinnedVersion, art.LibraryFileName)
	if _, err := os.Stat(installedPath); err != nil {
		t.Fatalf("expected installed library at %q: %v", installedPath, err)
	}

	// Second call must hit the versioned cache without any network call.
	_, err := autoLoadWithDeps(
		context.Background(),
		downloadDir,
		deps,
		WithDownloadBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithSkipSystemPaths(true),
	)
	if err != nil {
		t.Fatalf("cached AutoLoad failed: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP hits after cached load = %d, want 1", got)
	}
}

func TestAutoLoadMockHTTPChecksumMismatchCleansUp(t *testing.T) {
	entryName := "runtimes/test/native/highs.bin"
	zipBytes := makeMockZip(t, entryName, []byte("tampered-binary"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	art := abi.Artifact{
		GOOS:               runtime.GOOS,
		GOARCH:             runtime.GOARCH,
		ArchiveEntry:       entryName,
		LibraryFileName:    "libhighs.bin",
		CandidateFileNames: []string{"libhighs.bin"},
		SHA256:             sha256Hex([]byte("expected-different-bytes")),
	}
	deps := makeMockAutoLoadDeps(art, nil)
	downloadDir := t.TempDir()

	_, err := autoLoadWithDeps(
		context.Background(),
		downloadDir,
		deps,
		WithDownloadBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithSkipSystemPaths(true),
	)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("tampered download err = %v, want ErrChecksumMismatch", err)
	}

	versionedDir := filepath.Join(downloadDir, "highs-"+abi.PinnedVersion)
	entries, err := os.ReadDir(versionedDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected versioned cache dir to be clean after failed checksum, found %d entries", len(entries))
	}
}
