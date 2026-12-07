package highs

import (
	"fmt"

	"github.com/bububa/highsgo/internal/abi"
)

// Library represents a verified, loaded libhighs shared library.
//
// A Library is safe for concurrent use by multiple goroutines and lives for the
// process lifetime (native libraries are never unloaded).
type Library struct {
	api     *abi.API
	path    string
	version string
	gitHash string
}

// PinnedVersion returns the HiGHS version pinned by this release of highsgo.
func PinnedVersion() string {
	return abi.PinnedVersion
}

// Load validates path safety, verifies the file's SHA-256 digest against
// wantSHA256 before opening the shared library, binds all required HiGHS C
// symbols, and verifies the library version and HighsInt ABI width.
func Load(path, wantSHA256 string) (*Library, error) {
	api, resolved, err := abi.Load(path, wantSHA256)
	if err != nil {
		return nil, err
	}
	return newLibraryFromAPI(api, resolved), nil
}

func newLibraryFromAPI(api *abi.API, path string) *Library {
	ver := abi.PinnedVersion
	var gitHash string
	if api != nil {
		if api.Version != nil {
			if s := abi.GoString(api.Version()); s != "" {
				ver = s
			}
		}
		if api.GitHash != nil {
			gitHash = abi.GoString(api.GitHash())
		}
	}
	return &Library{
		api:     api,
		path:    path,
		version: ver,
		gitHash: gitHash,
	}
}

// Version returns the loaded HiGHS library version string (e.g. "1.16.1").
func (l *Library) Version() string {
	if l == nil {
		return ""
	}
	return l.version
}

// GitHash returns the upstream HiGHS build git hash reported by libhighs.
// It may return an empty string if the native library was compiled without git
// metadata (for example, the official Highs.Native Linux shared libraries).
func (l *Library) GitHash() string {
	if l == nil {
		return ""
	}
	return l.gitHash
}

// Path returns the canonical symlink-resolved filesystem path of the loaded library.
func (l *Library) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// ResetThreadScheduler releases memory held by HiGHS's thread-local scheduler
// owned by the calling OS thread.
//
// WARNING: Because Go goroutines migrate freely across OS threads, callers MUST
// pin the goroutine with runtime.LockOSThread() before running solves on that
// thread and calling ResetThreadScheduler on the same thread, and MUST ensure
// no Solve/presolve is currently active on that OS thread. Calling this from a
// worker thread or during an active solve may crash the process.
func (l *Library) ResetThreadScheduler(blocking bool) error {
	if l == nil || l.api == nil {
		return fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}
	var b abi.HighsInt
	if blocking {
		b = 1
	}
	l.api.ResetThreadScheduler(b)
	return nil
}

// ThreadSchedulerNumThreads returns the number of threads configured in HiGHS's
// thread-local scheduler for the calling OS thread, or 0 if no scheduler is
// initialized on the calling OS thread.
//
// As with ResetThreadScheduler, callers relying on thread-local scheduler state
// should pin the goroutine with runtime.LockOSThread().
func (l *Library) ThreadSchedulerNumThreads() (int, error) {
	if l == nil || l.api == nil {
		return 0, fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}
	return int(l.api.GetThreadSchedulerNumThreads()), nil
}

// NewModel creates a new isolated HiGHS optimization model.
//
// Sane defaults are applied automatically before opts:
//   - output_flag = false (suppress stdout solver logs)
//   - threads = 1 (avoid thread oversubscription across concurrent Go solves)
//
// Callers must call Close() on the returned Model when finished.
func (l *Library) NewModel(opts ...ModelOption) (*Model, error) {
	if l == nil || l.api == nil {
		return nil, fmt.Errorf("%w: nil Library", ErrInvalidInput)
	}
	h := l.api.Create()
	if h == 0 {
		return nil, fmt.Errorf("%w: Highs_create returned NULL", ErrNativeCall)
	}

	m := &Model{
		api:    l.api,
		handle: h,
		inf:    l.api.GetInfinity(h),
	}

	// Apply sane defaults.
	if err := m.SetOutputFlag(false); err != nil {
		_ = m.Close()
		return nil, err
	}
	if err := m.SetThreads(1); err != nil {
		_ = m.Close()
		return nil, err
	}

	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(m); err != nil {
			_ = m.Close()
			return nil, err
		}
	}

	return m, nil
}
