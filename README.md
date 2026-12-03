# HighsGo

[![Go Reference](https://pkg.go.dev/badge/github.com/bububa/highsgo.svg)](https://pkg.go.dev/github.com/bububa/highsgo)
[![Go](https://github.com/bububa/highsgo/actions/workflows/go.yml/badge.svg)](https://github.com/bububa/highsgo/actions/workflows/go.yml)
[![Goreleaser](https://github.com/bububa/highsgo/actions/workflows/goreleaser.yml/badge.svg)](https://github.com/bububa/highsgo/actions/workflows/goreleaser.yml)
[![GitHub go.mod Go version of a Go module](https://img.shields.io/github/go-mod/go-version/bububa/highsgo.svg)](https://github.com/bububa/highsgo)
[![GitHub license](https://img.shields.io/github/license/bububa/highsgo.svg)](https://github.com/bububa/highsgo/blob/master/LICENSE)
[![GitHub release](https://github.com/bububa/highsgo/releases/)](https://github.com/bububa/highsgo/releases/)

> Production-grade, pure-Go (`CGO_ENABLED=0`) [`purego`](https://github.com/ebitengine/purego) binding for the **HiGHS** optimization solver (`libhighs` `v1.16.0`, MIT license).

See **[USAGE.md](USAGE.md)** for complete LP, MILP, QP, `AutoLoad`, and cancellation examples, and **[DEVELOPMENT.md](DEVELOPMENT.md)** for architecture, testing, and upgrade workflows.

---

## Highlights

- **Zero `cgo`**: Compiles cleanly with `CGO_ENABLED=0` across platforms; only one external dependency (`github.com/ebitengine/purego`).
- **Fail-closed native loader**: Validates absolute paths, symlink resolution, regular-file & Unix non-group/world-writable permissions, constant-time SHA-256 verification **before** `dlopen`, all-or-nothing symbol binding, version verification (`1.16.0`), and `sizeof(HighsInt) == 4` ABI verification.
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
| Binary IP & MILP | Supported | `AddBinaryVar`, `AddIntVar`, `AddVarSpec`, `SetVarType` |
| Convex QP | Supported | `PassHessian`, `PassModel` |
| Batch sparse model loading (CSC/CSR) | Supported | `PassModel` |
| Incremental & bulk model edits | Supported | `AddVars`, `AddConstraints`, `SetVarsCost/Bounds/Type`, `ClearIntegrality`, `DeleteVars/Constraints*` |
| Warm start & LP basis | Supported | `SetSolution`, `SetSparseSolution`, `Basis`, `SetBasis`, `SetLogicalBasis` |
| Model / solution / options file I/O & naming | Supported | `ReadModel`, `WriteModel`, `WritePresolvedModel`, `WriteSolution*`, `Read/WriteOptions*`, `Set*Name` / `*ByName` |
| Long-running memory reclamation | Supported | `Model.ReleaseMemory`, `Library.ResetThreadScheduler` (requires `runtime.LockOSThread`) |
| Infeasibility diagnostics & relaxation | Supported | `Model.IIS`, `Model.IISLP`, `WithIISStrategy`, `Model.FeasibilityRelaxation` |
| Primal & dual certificate rays | Supported | `Model.PrimalRay`, `Model.DualRay`, `Model.DualUnboundednessDirection` |
| Multi-objective lexicographic optimization | Supported | `Model.AddLinearObjective`, `Model.SetLinearObjectives`, `Model.ClearLinearObjectives` |
| User callbacks (logs, MIP progress, solution injection) | Supported | `Model.SetCallback`, `Model.ClearCallback`, `CallbackAction` |
| Sensitivity analysis (LP ranging) | Supported | `Model.Ranging` |
| Presolve, postsolve, crossover & scaling | Supported | `Presolve`, `Postsolve`, `Crossover`, `ScaleVar`, `ScaleConstraint` |
| Model / LP / presolved / fixed LP & slice readback | Supported | `Model`, `LP`, `PresolvedLP`, `FixedLP`, `VarsByRange/Set`, `ConstraintsByRange/Set`, `EnsureColwise/Rowwise` |
| Simplex basis linear algebra | Supported | `BasicVariables`, `BasisInverseRow/Col`, `BasisSolve`, `BasisTransposeSolve`, `ReducedRow/Column` |
| Matrix-free QP Hessian Oracle (v1.16.0) | Supported | `PassHessianOracle`, `CheckHessianOracle` |
| Option & solver-info introspection, reset & build metadata | Supported | `NumOptions`, `OptionType`, `*OptionValues`, `SetOptionValue`, `ResetOptions`, `InfoType/Int/Int64/Float`, `Library.GitHash` |
| Zero-dependency linear expression builder | Supported | `NewExpr`, `LinExpr`, `AddExprConstraint` / `AddExprLE` / `AddExprGE` / `AddExprEQ` |
| Solver options (typed + generic) | Supported | `WithTimeLimit`, `WithThreads`, `WithOutputFlag`, `WithMIPRelGap`, `SetOption*` / `GetOption*` |
| Context deadlines & cooperative cancel | Supported | `Solve(ctx)` (`time_limit` + `Highs_setCallback` interrupt) |
| Verified local discovery & auto-download | Supported | `AutoLoad(ctx, dir, opts...)`, `Load(path, sha256)` |
| Concurrent multi-model solving | Supported | Independent `*Model` instances safe under `-race` |

---

## Pinned Binary Source & Platform Acceptance Matrix

- **Pinned HiGHS version**: `1.16.0` (commit `f3f113d230429a8c0014b12ab0dd1a3847e58c55`, MIT license)
- **Official binary distribution**: NuGet [`Highs.Native` `1.16.0`](https://api.nuget.org/v3-flatcontainer/highs.native/1.16.0/highs.native.1.16.0.nupkg) (archive SHA-256: `4adf6e561276b8c29a4e25b068a603109ef8e950ce21a52ced0e20cb4fae04ff`), chosen over `ERGO-Code/HiGHS` GitHub Releases because GitHub Releases ship static archives for macOS/Linux whereas `Highs.Native` provides official, self-contained MIT shared libraries with only standard OS runtime dependencies.
- **Verified C `HighsInt` width**: `4` bytes (`int32`), enforced at load time via `Highs_getSizeofHighsInt`.

Only platforms verified with real native integration and `-race` tests are enabled in [`internal/abi/platform_accepted.go`](internal/abi/platform_accepted.go). Unaccepted platforms fail closed with `highs.ErrUnsupportedPlatform`.

| Target (`GOOS/GOARCH`) | Acceptance Status | Archive Entry (`.nupkg`) | Verified Shared Library SHA-256 |
| :--- | :--- | :--- | :--- |
| `darwin/arm64` | **Accepted & Verified** (native + `-race`) | `runtimes/osx-arm64/native/highs.dylib` | `6df2c529ec865c12912bc25d0517bbb329acd4d10d7348e2963855642362dc8c` |
| `darwin/amd64` | Manifest-pinned (pending native verification) | `runtimes/osx-x64/native/highs.dylib` | `d1467df3066d62512967bb93f4acb82d3619abca75d2c3a82d5d1bd0728cce5d` |
| `linux/amd64` | **Accepted & Verified** (native + `-race`) | `runtimes/linux-x64/native/highs.so` | `c36f5d1c44f2a1c2c6e910132ad284086e5e123b00fb77b0cc8ed2ae09c17877` |
| `linux/arm64` | **Accepted & Verified** (native + `-race`) | `runtimes/linux-arm64/native/highs.so` | `83d1ebd43a1ee107549af061aba716bc9ab554ab4e4bcf211a5bd993019324b0` |
| `windows/amd64` | **Accepted & Verified** (native + `-race`) | `runtimes/win-x64/native/highs.dll` | `d09f3928e1809d3506e9047762afe37f1b386bfea32172730b14bca90ec7613d` |
| `windows/arm64` | Manifest-pinned (pending native verification) | `runtimes/win-arm64/native/highs.dll` | `eddd49ceeff11ff8ed2322bfb66d74c62dae9e5b2a097a3e0067e49bc21bbec9` |

See **[DEVELOPMENT.md](DEVELOPMENT.md)** for instructions on running native verification and promoting additional platforms.

---

## License

MIT License — see [LICENSE](LICENSE). HiGHS is also open-source under the MIT License.
