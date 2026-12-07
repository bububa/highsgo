# HighsGo

[![Go Reference](https://pkg.go.dev/badge/github.com/bububa/highsgo.svg)](https://pkg.go.dev/github.com/bububa/highsgo)
[![Go](https://github.com/bububa/highsgo/actions/workflows/go.yml/badge.svg)](https://github.com/bububa/highsgo/actions/workflows/go.yml)
[![Goreleaser](https://github.com/bububa/highsgo/actions/workflows/goreleaser.yml/badge.svg)](https://github.com/bububa/highsgo/actions/workflows/goreleaser.yml)
[![GitHub go.mod Go version of a Go module](https://img.shields.io/github/go-mod/go-version/bububa/highsgo.svg)](https://github.com/bububa/highsgo)
[![GitHub license](https://img.shields.io/github/license/bububa/highsgo.svg)](https://github.com/bububa/highsgo/blob/master/LICENSE)
[![GitHub release](https://github.com/bububa/highsgo/releases/)](https://github.com/bububa/highsgo/releases/)

> Production-grade, pure-Go (`CGO_ENABLED=0`) [`purego`](https://github.com/ebitengine/purego) binding for the **HiGHS** optimization solver (`libhighs` `v1.16.1`, MIT license).

See **[USAGE.md](USAGE.md)** for complete LP, MILP, QP, `AutoLoad`, and cancellation examples, and **[DEVELOPMENT.md](DEVELOPMENT.md)** for architecture, testing, and upgrade workflows.

---

## Highlights

- **Zero `cgo`**: Compiles cleanly with `CGO_ENABLED=0` across platforms; only one external dependency (`github.com/ebitengine/purego`).
- **Fail-closed native loader**: Validates absolute paths, symlink resolution, regular-file & Unix non-group/world-writable permissions, constant-time SHA-256 verification **before** `dlopen`, all-or-nothing symbol binding, version verification (`1.16.1`), and `sizeof(HighsInt) == 4` ABI verification.
- **Cross-platform `AutoLoad`**: Discovers verified local libraries (deduplicating symlinked physical files), or downloads, extracts, SHA-256-verifies, and atomically installs the official MIT-licensed `Highs.Native` package into a `0700` versioned cache directory.
- **Ergonomic, safe modeling API**: Strongly typed Go API for continuous LP, 0-1 IP, MILP, and convex QP (`PassHessian` & `PassModel`), duplicate constraint term merging, Go-owned `*Solution` snapshots safe after `Model.Close()`, sane defaults (`output_flag=false`, `threads=1`), and concurrent-safe independent `*Model` instances.
- **First-class `context.Context` support**: Tightens `time_limit` to context deadlines (restoring afterwards) and wires `ctx.Done()` into HiGHS interrupt callbacks via a single leak-free process-wide callback trampoline.

---

## Quick Start

```bash
go get github.com/bububa/highsgo
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"math"

	"github.com/bububa/highsgo/highs"
)

func main() {
	ctx := context.Background()

	lib, err := highs.AutoLoad(ctx, "")
	if err != nil {
		log.Fatal(err)
	}

	m, err := lib.NewModel()
	if err != nil {
		log.Fatal(err)
	}
	defer m.Close()

	// Minimize 2x + 3y subject to x + y >= 4, x + 2y >= 6, x, y >= 0
	x, _ := m.AddContinuousVar(0, math.Inf(1), 2)
	y, _ := m.AddContinuousVar(0, math.Inf(1), 3)
	_, _ = m.AddGE(4, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 1})
	_, _ = m.AddGE(6, highs.Term{Var: x, Coeff: 1}, highs.Term{Var: y, Coeff: 2})

	sol, err := m.Solve(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("status=%s obj=%.4f x=%.4f y=%.4f\n", sol.Status, sol.Objective, sol.Value(x), sol.Value(y))
}
```

---

## Feature Matrix

| Capability | Status | API |
| :--- | :---: | :--- |
| Continuous LP (min/max, primal & dual) | Supported | `AddContinuousVar`, `AddConstraint` / `AddEQ` / `AddLE` / `AddGE`, `Solve` |
| Binary IP & MILP (with solution history pool) | Supported | `AddBinaryVar`, `AddIntVar`, `AddVarSpec`, `SetVarType`, `WithSaveMIPSolutions`, `WithMIPSolutionPool`, `SavedMIPSolutions` |
| Convex QP | Supported | `PassHessian`, `PassModel` |
| Batch sparse model loading (CSC/CSR) | Supported | `PassModel` |
| Incremental & bulk model edits | Supported | `AddVars`, `AddConstraints`, `SetVarsCost/Bounds/Type`, `ClearIntegrality`, `DeleteVars/Constraints*` |
| Warm start & LP basis (memory + HiGHS v2 `.bas` files) | Supported | `SetSolution`, `SetSparseSolution`, `Basis`, `SetBasis`, `SetLogicalBasis`, `WriteBasis*`, `ReadBasis*` |
| Model / solution / options file I/O & naming | Supported | `ReadModel`, `WriteModel`, `WritePresolvedModel`, `WriteSolution*`, `Read/WriteOptions*`, `Set*Name` / `*ByName` |
| Long-running memory reclamation | Supported | `Model.ReleaseMemory`, `Library.ResetThreadScheduler`, `Library.ThreadSchedulerNumThreads` (requires `runtime.LockOSThread`) |
| Infeasibility diagnostics & relaxation | Supported | `Model.IIS`, `Model.IISLP`, `WithIISStrategy`, `Model.FeasibilityRelaxation` |
| Primal & dual certificate rays | Supported | `Model.PrimalRay`, `Model.DualRay`, `Model.DualUnboundednessDirection` |
| Multi-objective lexicographic optimization | Supported | `Model.AddLinearObjective`, `Model.SetLinearObjectives`, `Model.ClearLinearObjectives` |
| User callbacks (logs, MIP progress, cut pool, solution injection) | Supported | `Model.SetCallback`, `Model.ClearCallback`, `CallbackMipGetCutPool`, `CutPool`, `CallbackAction` |
| Sensitivity analysis (LP ranging) | Supported | `Model.Ranging` |
| Presolve, postsolve, crossover & scaling | Supported | `Presolve`, `Postsolve`, `Crossover`, `ScaleVar`, `ScaleConstraint` |
| Model / LP / presolved / fixed / standard-form LP & slice readback | Supported | `Model`, `LP`, `PresolvedLP`, `FixedLP`, `StandardFormLP`, `VarsByRange/Set`, `ConstraintsByRange/Set`, `EnsureColwise/Rowwise` |
| Simplex basis linear algebra | Supported | `BasicVariables`, `BasisInverseRow/Col`, `BasisSolve`, `BasisTransposeSolve`, `ReducedRow/Column` |
| Matrix-free QP Hessian Oracle (v1.16.0) | Supported | `PassHessianOracle`, `CheckHessianOracle` |
| HiPO interior-point solver plugin (opt-in) | Supported | `WithHiPOExtras(true)`, `Library.AutoInitExtras`, `Library.InitExtras`, `WithSolver("hipo")` |
| Option & solver-info introspection, reset & build metadata | Supported | `NumOptions`, `OptionType`, `*OptionValues`, `SetOptionValue`, `ResetOptions`, `InfoType/Int/Int64/Float`, `Library.GitHash` |
| Zero-dependency linear & quadratic expression builders | Supported | `NewExpr`, `LinExpr`, `AddExpr*`, `SetExprObjective`, `NewQuadExpr`, `QuadExpr`, `SetQuadObjective` |
| Solver options (typed + generic) | Supported | `WithTimeLimit`, `WithThreads`, `WithOutputFlag`, `WithMIPRelGap`, `SetOption*` / `GetOption*` |
| Context deadlines & cooperative cancel | Supported | `Solve(ctx)` (`time_limit` + `Highs_setCallback` interrupt) |
| Verified local discovery & auto-download | Supported | `AutoLoad(ctx, dir, opts...)`, `Load(path, sha256)` |
| Concurrent multi-model solving | Supported | Independent `*Model` instances safe under `-race` |

---

## Pinned Binary Source & Platform Acceptance Matrix

- **Pinned HiGHS version**: `1.16.1` (commit `ae2dc9ee986af5687dc9c0bf2759f3d5e8b558da`, MIT license)
- **Official binary distribution**: NuGet [`Highs.Native` `1.16.1`](https://api.nuget.org/v3-flatcontainer/highs.native/1.16.1/highs.native.1.16.1.nupkg) (archive SHA-256: `e3195f3930d61319747d749365624fa29e93c08bcd3e672cff823de7569401a5`), chosen over `ERGO-Code/HiGHS` GitHub Releases because GitHub Releases ship static archives for macOS/Linux whereas `Highs.Native` provides official, self-contained MIT shared libraries with only standard OS runtime dependencies.
- **Verified C `HighsInt` width**: `4` bytes (`int32`), enforced at load time via `Highs_getSizeofHighsInt`.

Only platforms verified with real native integration and `-race` tests are enabled in [`internal/abi/platform_accepted.go`](internal/abi/platform_accepted.go). Unaccepted platforms fail closed with `highs.ErrUnsupportedPlatform`.

| Target (`GOOS/GOARCH`) | Acceptance Status | Archive Entry (`.nupkg`) | Verified Shared Library SHA-256 |
| :--- | :--- | :--- | :--- |
| `darwin/arm64` | **Accepted & Verified** (native + `-race`) | `runtimes/osx-arm64/native/highs.dylib` | `87aab0a5fcd5942179351d4121b7a5f92c3f8c3481859554d4a9208f78ae29cf` |
| `darwin/amd64` | Manifest-pinned (pending native verification) | `runtimes/osx-x64/native/highs.dylib` | `4457813d7697ac6a9082c7bc00ba0cc869ee63e80a4cc66c36f77e545016794b` |
| `linux/amd64` | **Accepted & Verified** (native + `-race`) | `runtimes/linux-x64/native/highs.so` | `8c87c005d4ec6fd47c29c7d38cb6d8d653922136b75d0d9ceadb0dd7bcc4a186` |
| `linux/arm64` | **Accepted & Verified** (native + `-race`) | `runtimes/linux-arm64/native/highs.so` | `23ffe7606aee851981a050509503c96d3f20cdc53556890be405f5a0d6ec0db3` |
| `windows/amd64` | **Accepted & Verified** (native + `-race`) | `runtimes/win-x64/native/highs.dll` | `37877d8520e339fd3434d9cb6245b4355a0f9d50a6076debf9055845ae0a6872` |
| `windows/arm64` | Manifest-pinned (pending native verification) | `runtimes/win-arm64/native/highs.dll` | `d3ddd608dabb22687b87c9138854b71fcb8b352f06de7590f9691e447491a059` |

See **[DEVELOPMENT.md](DEVELOPMENT.md)** for instructions on running native verification and promoting additional platforms.

### Optional HiPO Interior-Point Plugin (`Highs.Native.Extras` `1.16.1`)

- **Opt-in only**: Unlike MIT-licensed `Highs.Native`, the official NuGet [`Highs.Native.Extras` `1.16.1`](https://api.nuget.org/v3-flatcontainer/highs.native.extras/1.16.1/highs.native.extras.1.16.1.nupkg) package (archive SHA-256: `49cf50d96af8aa86ab6d92b121733b2e2e39f9fdad2af6954633dc4a9a532bb0`) includes third-party dependencies (AMD, METIS, OpenBLAS on Linux/Windows) licensed under **`Apache-2.0 AND BSD-3-Clause`**. Enable explicitly via `highs.WithHiPOExtras(true)` on `AutoLoad`, `lib.AutoInitExtras`, or `lib.InitExtras`.

| Target (`GOOS/GOARCH`) | Archive Entry (`.nupkg`) | Verified `libhighs_extras` SHA-256 |
| :--- | :--- | :--- |
| `darwin/arm64` | `runtimes/osx-arm64/native/libhighs_extras.dylib` | `5a84a8ea5a29fd55bbccf27dd9b768074a9eed3451e9986ed4db846af8db11a0` |
| `darwin/amd64` | `runtimes/osx-x64/native/libhighs_extras.dylib` | `ba7720d7faa76cb65d849e13e4c58c8df3731bfa0e6fe356e229497e760b00cd` |
| `linux/amd64` | `runtimes/linux-x64/native/libhighs_extras.so` | `905a45ed406c4a222fefe45789aa89b030e3089920c684a6fa687db3ec766783` |
| `linux/arm64` | `runtimes/linux-arm64/native/libhighs_extras.so` | `0f537fdd7aabd2e279b525d31d7747cf730b9512d0c6cdf7af8a74e04f5bd645` |
| `windows/amd64` | `runtimes/win-x64/native/highs_extras.dll` | `477b7f92f3a1dddd03fbb9ea98e0a202a3f87b62fec94d74e57a0ccc1a96a66c` |
| `windows/arm64` | `runtimes/win-arm64/native/highs_extras.dll` | `2743e2c548c63579f661bc86a4ef626f2e25a0ed3fbc8c541ad404cc0be1d113` |

---

## License

MIT License — see [LICENSE](LICENSE). HiGHS is also open-source under the MIT License.
