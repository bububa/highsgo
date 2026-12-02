# AGENTS.md — Repository Engineering Rules for `github.com/bububa/highsgo`

All agents and contributors modifying this repository MUST obey these invariants:

## 1. Zero `cgo` & Minimal Dependencies
- Never use `import "C"` in any production package.
- All packages must build, vet, and pass unit tests with `CGO_ENABLED=0`.
- Keep `github.com/ebitengine/purego` as the **sole** direct external dependency in `go.mod` (Go standard library for everything else).
- Encapsulate all `purego` imports inside `internal/abi`; public package `highs` must not import `purego`.

## 2. Strict ABI & Loader Discipline (`internal/abi`)
- **Complete symbol coverage**: Every field in `abi.API` must be a `func` registered in `(*API).symbols()` with explicit ownership comments (`owned` vs `borrowed`). Never weaken `TestSymbolsCoverEveryAPIField`.
- **All-or-nothing binding**: Resolve every symbol address before binding any function pointer.
- **Never unload native libraries**: Never call `dlclose` or `FreeLibrary`. Loaded `libhighs` instances stay mapped for the process lifetime.
- **Path & checksum verification before `dlopen`**:
  - Reject empty paths, NUL bytes, relative paths (for explicit `Load`), UNC/device paths on Windows, non-regular files, and group/world-writable files or parent directories on Unix.
  - Resolve symlinks first, verify regular file + SHA-256 in constant time **before** calling `dlopen`/`LoadLibrary`.
  - Never add an option or bypass to disable SHA-256 verification.
- **Post-load ABI verification**: Verify `Highs_version()`, `Highs_versionMajor`/`Minor`/`Patch`, and `Highs_getSizeofHighsInt() == 4` (`int32`) immediately after loading; fail closed with `ErrVersionMismatch` on any discrepancy.

## 3. Memory, Callback & Concurrency Safety
- Copy all C strings and solution arrays into Go-owned memory before returning; `*Solution` must remain completely safe after `Model.Close()`.
- Never rely on `runtime.SetFinalizer` / `runtime.AddCleanup` for native HiGHS handle cleanup; require explicit `Close()` and keep `Close()` idempotent.
- Never allocate a new `purego.NewCallback` per `Model` or per `Solve` call (`purego` has a fixed process-wide callback table). Reuse the single `sync.Once` trampoline in `internal/abi/callback_purego.go` and pass only opaque integer tokens (`uintptr`), never raw Go pointers, through `user_callback_data`.
- Synchronously stop/detach callbacks and join cancellation watcher goroutines (no-deadline join) before `Solve` releases `m.mu`.
- Keep `noCopy` embedded in `Model` and serialize all native calls on a single `*Model` with `m.mu`.

## 4. Platform Acceptance Gate & Version Upgrades
- Only mark a `GOOS/GOARCH` target accepted in `internal/abi/platform_accepted.go` after running the real native integration and `-race` test suite on that platform.
- Never invent or guess HiGHS release URLs, C API signatures, enum constants, `HighsInt` widths, or SHA-256 digests. Always verify them against the official `highs_c_api.h` and real downloaded `Highs.Native` `.nupkg` artifacts.
- Keep `README.md` platform matrix, `internal/abi/manifest.go`, `internal/abi/platform_accepted.go`, and `.github/workflows/go.yml` strictly synchronized.

## 5. Required Verification Before Completing Changes
Run and verify all of the following:
```bash
gofmt -l .
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
go test -race -count=1 ./...
```
