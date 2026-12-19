# Mutation testing

> gremlins v0.6.0, settings and thresholds in `.gremlins.yaml` (plain numbers: efficacy 99, mutant-coverage 99;
> gremlins fails when the measured value is <= the threshold). Run locally with `make mutation` (the PR set) and
> `make mutation-full` (the weekly exhaustive run over `./internal/domain`).

## What runs where

| Where | Target | Packages |
|---|---|---|
| CI `mutation-fast` (every PR and push, blocking, 30 min, `ulimit -v 4000000`) | `make mutation` | `MUTATION_FAST_PKGS`: every package under `internal/domain` except `shared/` = every class-A aggregate package (PBT.md "Model-based coverage"); today `./internal/domain/product/`. Each package runs on its own and the loop stops at the first one below the thresholds. A new aggregate package joins automatically. |
| `scheduled.yml` `mutation` (weekly, dispatch) | `gremlins unleash ./internal/domain` | the whole domain layer incl. `shared/gs1` |

Before this change `mutation-fast` ran `gremlins unleash ./internal/domain/product` directly and `make mutation` used
the single `MUTATION_FAST_PKG`; both now go through the one Makefile list.

## Measurements (per package, `go clean -testcache`, private GOCACHE, macOS arm64)

| Package | Class | Before (origin/develop) | After (this branch) |
|---|---|---|---|
| `internal/domain/product` | A | 148 killed / 0 lived / 0 not covered: efficacy 100.00 %, coverage 100.00 % | 148 killed / 0 lived / 0 not covered: efficacy 100.00 %, coverage 100.00 % |
| `internal/domain/shared/gs1` | B / D (weekly only) | 156 killed / 0 lived / 0 not covered: 100.00 % / 100.00 % | 156 / 0 / 0: 100.00 % / 100.00 % |

Both packages were already at 100 % before the wave; the score cannot rise, but the killing tests now include the
model-based tests (`TestProductModelProp`, which gremlins runs at rapid's default 100 checks, together with its
coverage twin). No equivalent mutants, no package left out of the PR loop, thresholds unchanged.
