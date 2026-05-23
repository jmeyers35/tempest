# Go Test Scenario API Design

## Summary

Tempest will shift from executable `main.go` demos and direct simulator orchestration to a Go test-native scenario API. Users should be able to stamp out deterministic fault-injection campaigns in ordinary `*_test.go` files and run them with standard Go tooling:

```bash
go test ./...
```

The primary public API will live at the module root:

```go
import "github.com/jmeyers35/tempest"
```

The new obvious path is:

```go
func TestPaymentScenario(t *testing.T) {
    tempest.NewScenario(t, PaymentWorkflow).
        WithName("payment fault campaign").
        WithSeed(12345).
        WithRuns(100).
        WithArgs(100).
        WithActivity(ProcessPayment).
        WithActivityBehavior(ProcessPayment, tempest.ActivityBehavior{
            Name:        "ProcessPayment",
            FailureRate: 0.05,
            TimeoutRate: 0.02,
            MinLatency:  50 * time.Millisecond,
            MaxLatency:  200 * time.Millisecond,
        }).
        WithInvariant("payment amount stays positive", func() bool {
            return amount > 0
        }).
        Run()
}
```

No backward compatibility is required. Existing examples and documentation should be replaced with test-first usage.

## Goals

- Make Tempest scenarios run under normal Go test runners and CI/CD infrastructure.
- Treat a scenario as a multi-run deterministic campaign, not a single workflow execution.
- Exercise injected faults, timeouts, latency, and invariants across many seeded runs.
- Use `testing.T.Run` subtests for each scenario attempt.
- Fail fast by default.
- Print enough reproduction data for any failed run.
- Make the root module package the documented user-facing API.
- Replace current executable examples with `*_test.go` examples.

## Non-goals for the first version

- Backward-compatible simulator API shims.
- Collect-all-failures mode.
- Dedicated `WithRunSeed(...)` helper.
- Table/suite helper API.
- Parallel scenario runs.
- Machine-readable JSON reports.

These can be added later if the core scenario API proves useful.

## Public API Shape

### Scenario construction

The main entrypoint is:

```go
func NewScenario(t testing.TB, workflow any) *Scenario
```

`testing.TB` keeps the API usable with `*testing.T`, `*testing.B`, or future test harnesses that satisfy the same interface. `NewScenario` stores the test handle, marks helper frames with `t.Helper()`, and validates that `workflow` is non-nil.

### Builder methods

The first version should include:

```go
func (s *Scenario) WithName(name string) *Scenario
func (s *Scenario) WithSeed(seed uint64) *Scenario
func (s *Scenario) WithRuns(runs int) *Scenario
func (s *Scenario) WithArgs(args ...any) *Scenario
func (s *Scenario) WithConfig(config SimulatorConfig) *Scenario
func (s *Scenario) WithActivity(activity any) *Scenario
func (s *Scenario) WithActivityBehavior(activity any, behavior ActivityBehavior) *Scenario
func (s *Scenario) WithInvariant(name string, check func() bool) *Scenario
func (s *Scenario) WithRegister(register func(*Simulator)) *Scenario
func (s *Scenario) Run()
```

`WithRegister` is an escape hatch for simulator capabilities that do not yet have first-class builder methods.

The root package should expose the scenario-facing types users need, including `ActivityBehavior`, `ActivityCall`, `FaultRecord`, `EventRecord`, `SimulatorConfig`, `DefaultConfig`, and any invariant error type that can appear in failure reports. These can be implemented directly in the root package or type-aliased from an internal package, but normal users should not need to import `pkg/simulator`.

### Run semantics

`Run()` fails the test itself. It does not return an error.

For each scenario attempt, `Run()` creates a subtest:

```text
run-000_seed-11400714819323198485
run-001_seed-14813675350809533578
run-002_seed-18111436184295868671
```

Each subtest creates a fresh simulator instance, registers the workflow, activities, behavior-backed activities, invariants, and custom registration hook, then executes the workflow with `WithArgs(...)`.

If a run fails, Tempest fails that subtest and stops launching later runs. Passing runs stay quiet except for standard `go test -v` subtest output.

## Scenario Runs and Seeds

A scenario has a base seed:

```go
.WithSeed(12345)
```

If omitted, Tempest generates a base seed from wall-clock time. Generated seeds must be logged at scenario start or at least on failure so the run is reproducible.

Each run derives its simulator seed from the base seed and run index using a stable mixing function:

```text
derivedSeed = stableHash(baseSeed, runIndex)
```

Do not use plain `baseSeed + runIndex`; adjacent seeds can produce correlated pseudo-random streams depending on the generator. A small deterministic uint64 mixer is enough.

A failed run can be reproduced either by rerunning the full campaign with the same base seed:

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithSeed(12345).
    WithRuns(100).
    Run()
```

or by using the reported derived seed as a one-run campaign:

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithSeed(11400714819323198485).
    WithRuns(1).
    Run()
```

A future `WithRunSeed(...)` helper can make targeted reproduction more explicit, but it is not required for the first version.

## Failure Reporting

On failure, Tempest should print a compact report for the failing run:

```text
scenario "payment fault campaign" failed
run index: 37
seed: 987654
workflow: PaymentWorkflow
args: [100]
error: activity error: processor unavailable

activity calls:
  1. ProcessPayment args=[100] latency=122ms error="processor unavailable"

fault history:
  1. tick=3 type=ActivityFailure target=ProcessPayment details="processor unavailable"

recent events:
  1. tick=0 WorkflowStart Workflow execution started
  2. tick=1 Tick Tick 1 processed at 1970-01-01T00:01:00Z
```

The report should include:

- scenario name
- run index
- derived seed
- workflow name
- workflow args
- returned workflow/simulator/invariant error
- activity call history
- fault history
- a bounded event history summary

The event summary should be bounded to avoid noisy CI output. A tail of recent events is sufficient for the first version.

## Validation and Error Handling

Builder methods should validate what they can immediately and fail through `testing.TB` with helper frames marked:

- nil workflow fails in `NewScenario`
- empty scenario names can fall back to a workflow-derived name
- `WithRuns(0)` or negative runs fail immediately
- nil activities fail immediately when possible
- nil invariant checks fail immediately

Registration and workflow validation errors that require simulator construction are reported inside the relevant subtest with the full failure report.

Errors should not pass silently. If `Run()` cannot build or execute a scenario run, the owning subtest must fail.

## Package and Example Layout

The documented public API will be the module root package:

```text
.
├── scenario.go
├── simulator.go or internal/simulator/...
├── examples/
│   ├── basic/basic_test.go
│   ├── fault-injection/fault_injection_test.go
│   ├── payment-processing/payment_processing_test.go
│   └── race-condition/race_condition_test.go
└── README.md
```

The existing lower-level simulator implementation may stay as an internal implementation detail or be moved into the root package. Since backward compatibility is not required, exported package structure should optimize for the new test-first API rather than preserving old imports.

Executable example files should be replaced with tests. Documentation should show:

```bash
go test ./examples/...
```

instead of `go run examples/...`.

## Testing Strategy

Implementation should be test-driven.

Core tests should cover:

1. `Run()` creates one subtest per configured run when all runs pass.
2. `Run()` fails fast and does not launch later runs after the first failure.
3. each run receives a deterministic derived seed.
4. same base seed and run index derive the same seed across executions.
5. `WithArgs(...)` passes workflow arguments to the simulator.
6. `WithActivity(...)` registers normal activities.
7. `WithActivityBehavior(...)` registers behavior-backed activities.
8. `WithInvariant(...)` registers invariant checks.
9. failure reports include scenario name, run index, seed, args, activity calls, fault history, and recent events.
10. invalid builder inputs fail through the test handle.

Because `testing.T` is hard to inspect directly, tests can use a small fake `testing.TB` where possible. Behavior requiring real subtests should be verified with package-level tests that intentionally exercise successful scenarios; failure formatting can be tested through report-building helpers.

## Migration of Documentation

README quick start should be rewritten around `*_test.go` usage. It should emphasize:

- no separate `main` file
- normal `go test` execution
- multi-run campaigns by default
- deterministic seeds for reproduction
- per-run subtest names

The examples README files should describe how to run each example with Go test commands and what failure demonstrates, if an example intentionally fails.

## Open Questions Deferred

- Should Tempest eventually support `CollectFailures()` to run all attempts and summarize multiple failures?
- Should targeted reproduction get first-class `WithRunSeed(...)` syntax?
- Should reports support JSON for CI artifact ingestion?
- Should scenario runs support parallel execution when workflows and invariants are isolated?
