# Development Guide

## Architecture

`github.com/bububa/highsgo` is split into two packages with a strict boundary:

- **`internal/abi`**:
  - Owns the `github.com/ebitengine/purego` dependency, platform dynamic-library loading (`dlopen`/`dlsym` on Unix, `LoadLibrary`/`GetProcAddress` on Windows — never `dlclose`/`FreeLibrary`), path & permission checks (`perms_*.go`), SHA-256 verification, version and `HighsInt` width verification (`load.go`), pinned artifact manifest (`manifest.go`), platform acceptance gate (`platform_accepted.go`), C API constants (`constants.go`), full function pointer table (`api.go`), and the two single-slot process-wide callback trampolines (`callback_purego.go`).
  - `TestSymbolsCoverEveryAPIField` uses reflection to enforce that every field of `abi.API` is a `func` registered in `(*API).symbols()`.
- **`highs`**:
  - Provides the public, idiomatic Go API (`Library`, `AutoLoad`, `Model`, `Solution`, typed enums, sentinel errors, options, and cooperative context cancellation).
  - Never imports `purego` or `C`.
  - Copies all solver outputs into Go-owned slices so `*Solution` is independent of `*Model` lifetime.

### HiGHS v1.16.1 ABI Notes

- `HighsInt` is 32-bit (`int32`, verified at load time via `Highs_getSizeofHighsInt() == 4`).
- `Highs_version()` returns `"1.16.1"` (without a leading `"v"`), matching `Highs_versionMajor()==1`, `Highs_versionMinor()==16`, `Highs_versionPatch()==1`.
- Starting in HiGHS v1.16.0, `Highs_getSolution` returns `kHighsStatusError` (`-1`) when no primal solution exists (such as infeasible or unbounded models) and leaves output arrays untouched. `Model.Solve` checks both `Highs_getSolution`'s return code and `primal_solution_status` / `dual_solution_status` before exposing slices.
- `Model.Solve` calls `Highs_zeroAllClocks` before `Highs_run` so cumulative solver clocks from previous solves do not prematurely trip `time_limit`.
- **Two-slot process-wide callback trampolines (`internal/abi/callback_purego.go`)**: Because `purego.NewCallback` draws from a fixed process-wide table, `highsgo` allocates at most two trampolines via `sync.Once` — one shared by `Highs_setCallback` (cooperative cancellation across Simplex/IPM/MIP/QP/PDLP + user callbacks) and one shared by `Highs_passHessianOracle`. Both dispatch by opaque integer tokens (`uintptr`) stored in Go-side registries, never passing raw Go pointers across FFI.
- **Intentional omission of `Highs_getOptionName`**: Upstream HiGHS v1.16.1 allocates the returned string via `malloc()` inside `libhighs` without exporting a matching `Highs_free()`. Freeing across C runtime heaps is unsafe on Windows static-CRT `highs.dll`, so `Highs_getOptionName` is deliberately omitted while all other option introspection APIs (`NumOptions`, `OptionType`, `*OptionValues`, `ResetOptions`) are supported.

---

## Build, Vet & Test Commands

### Pure-Go (`CGO_ENABLED=0`) build, vet, and mock tests (no `libhighs` required)

```bash
gofmt -l .
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
```

### Real-native integration & `-race` tests

Option A — let `AutoLoad` download and verify `libhighs` into your user cache directory automatically:

```bash
HIGHS_ALLOW_DOWNLOAD=1 CGO_ENABLED=0 go test -v -count=1 ./...
HIGHS_ALLOW_DOWNLOAD=1 go test -race -count=1 ./...
```

Option B — point directly to an already-verified local shared library:

```bash
HIGHS_LIB_PATH=/path/to/libhighs.dylib CGO_ENABLED=0 go test -v -count=1 ./...
HIGHS_LIB_PATH=/path/to/libhighs.dylib go test -race -count=1 ./...
```

### Cross-compilation smoke checks

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
```

---

## Promoting a New Platform

1. Run the real native integration and `-race` test suites on real hardware or CI for that `GOOS/GOARCH` target (temporarily enabling the target in `internal/abi/platform_accepted.go`).
2. Verify runtime shared-library dependencies (`otool -L` on macOS, `ldd` / `objdump -p` on Linux, PE import table on Windows) to ensure no unexpected third-party libraries are required.
3. Add `"<goos>/<goarch>": true` to `acceptedPlatforms` in `internal/abi/platform_accepted.go`.
4. Add the platform runner to the `native` matrix in `.github/workflows/go.yml`.
5. Update the platform acceptance table in `README.md`.

---

## HiGHS Version Upgrade Contract

When upgrading the pinned HiGHS version:

1. Download the official `Highs.Native.<ver>.nupkg` from NuGet (`https://api.nuget.org/v3-flatcontainer/highs.native/<ver>/highs.native.<ver>.nupkg`) and verify `Highs.Native.nuspec` license (`MIT`) and commit hash.
2. Fetch `highs/interfaces/highs_c_api.h` and `highs/lp_data/HighsCallbackStruct.h` from the matching `ERGO-Code/HiGHS` git tag.
3. Diff every constant in `internal/abi/constants.go`, every function signature in `internal/abi/api.go`, and `CallbackDataIn` layout against the new headers.
4. Compute real SHA-256 digests of the `.nupkg` and every extracted platform shared library (`runtimes/*/native/*`), and inspect external dynamic dependencies on each platform. Repeat for the matching `Highs.Native.Extras.<ver>.nupkg` if updated.
5. Update `internal/abi/manifest.go` (`PinnedVersion`, `PinnedMajor`, `PinnedMinor`, `PinnedPatch`, `PinnedCommit`, `PinnedArchiveName`, `PinnedArchiveSHA256`, `PinnedExtrasArchiveName`, `PinnedExtrasArchiveSHA256`, and per-platform `SHA256` entries) and `README.md`.
6. Reset `internal/abi/platform_accepted.go` to only platforms re-verified against the new native binaries.
7. Run the full verification suite (`gofmt`, `CGO_ENABLED=0 go build`, `go vet`, `go test -count=1`, and native `go test -race -count=1`).
