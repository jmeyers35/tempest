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
        WithArgs(PaymentRequest{Amount: 100}).
        WithActivityBehavior(ProcessPayment, tempest.ActivityBehavior{
            Name:        "ProcessPayment",
            FailureRate: 0.05,
            TimeoutRate: 0.02,
            MinLatency:  50 * time.Millisecond,
            MaxLatency:  200 * time.Millisecond,
        }).
        WithProperty(tempest.ResultProperty[PaymentResult](
            "invalid payments never complete",
            func(run tempest.TypedRunResult[PaymentResult]) error {
                input := run.Args[0].(PaymentRequest)
                if input.Amount <= 0 && run.Result.Status == "completed" {
                    return fmt.Errorf("invalid payment completed")
                }
                return nil
            },
        )).
        Run()
}
```

No backward compatibility is required. Existing examples and documentation should be replaced with test-first usage.

## Goals

- Make Tempest scenarios run under normal Go test runners and CI/CD infrastructure.
- Treat a scenario as a multi-run deterministic campaign, not a single workflow execution.
- Exercise injected faults, timeouts, latency, and properties across many seeded runs.
- Use `testing.T.Run` subtests for each scenario attempt.
- Fail fast by default.
- Print enough reproduction data for any failed run.
- Make the root module package the documented user-facing API.
- Replace current executable examples with `*_test.go` examples.
- Frame correctness checks as behavioral properties, not implementation-call assertions.

## Non-goals for the first version

- Backward-compatible simulator API shims.
- Collect-all-failures mode.
- Dedicated `WithRunSeed(...)` helper.
- Table/suite helper API.
- Parallel scenario runs.
- Machine-readable JSON reports.
- Full model-checking, differential-testing, or Porcupine-style operation-history APIs.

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
func (s *Scenario) WithProperty(property Property) *Scenario
func (s *Scenario) WithRegister(register func(*Simulator)) *Scenario
func (s *Scenario) Run()
```

`WithRegister` is an escape hatch for simulator capabilities that do not yet have first-class builder methods.

The root package should expose the scenario-facing types users need, including `ActivityBehavior`, `ActivityCall`, `FaultRecord`, `EventRecord`, `SimulatorConfig`, `DefaultConfig`, `Property`, `RunResult`, `TypedRunResult`, and any property error type that can appear in failure reports. These can be implemented directly in the root package or type-aliased from an internal package, but normal users should not need to import `pkg/simulator`.

### Run semantics

`Run()` fails the test itself. It does not return an error.

For each scenario attempt, `Run()` creates a subtest:

```text
run-000_seed-11400714819323198485
run-001_seed-14813675350809533578
run-002_seed-18111436184295868671
```

Each subtest creates a fresh simulator instance, registers the workflow, activities, behavior-backed activities, properties, and custom registration hook, then executes the workflow with `WithArgs(...)`.

If simulator setup, workflow execution infrastructure, result decoding, or a property check fails, Tempest fails that subtest and stops launching later runs. A workflow returning an application error is treated as an observable workflow outcome in `RunResult.WorkflowError`, not as an immediate harness failure. If no properties are configured, Tempest installs a default no-workflow-error property so basic scenarios still fail on unexpected workflow errors. Passing runs stay quiet except for standard `go test -v` subtest output.

## Property System

### Design principle

Tempest properties should describe business behavior under faults. They should not primarily be mocks or activity-count assertions.

The default assertion surfaces are:

- workflow inputs
- workflow outputs
- workflow errors
- test-owned domain fakes or reference models
- eventually, operation histories

Tempest still records diagnostic traces: activity calls, injected faults, latency, and simulator events. Those traces are useful for failure reports and advanced runtime properties, but they should not be the primary API shown for business correctness. This follows the direction of systems such as FoundationDB workloads, Jepsen histories, Porcupine models, Antithesis properties, and TigerBeetle checkers: assertions are strongest when they validate observable behavior or an abstract model, not incidental implementation steps.

### Property interface

The core property API should be small:

```go
type Property interface {
    Name() string
    Check(run RunResult) error
}
```

Users normally create properties through helper constructors rather than implementing the interface directly.

### Run properties

A run property executes after each workflow execution. It receives the externally visible result of that scenario attempt:

```go
type RunResult struct {
    ScenarioName  string
    RunIndex      int
    BaseSeed      uint64
    Seed          uint64 // derived run seed
    Args          []any

    WorkflowName  string
    WorkflowError error

    Trace         Trace
}

func (r RunResult) WorkflowResult(valuePtr any) error
```

Constructor:

```go
func RunProperty(name string, check func(RunResult) error) Property
```

Example:

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithProperty(tempest.RunProperty("invalid payments never complete", func(run tempest.RunResult) error {
        var result PaymentResult
        if err := run.WorkflowResult(&result); err != nil {
            return err
        }

        input := run.Args[0].(PaymentRequest)
        if input.Amount <= 0 && result.Status == "completed" {
            return fmt.Errorf("invalid payment completed")
        }
        return nil
    })).
    Run()
```

### Typed result properties

Many workflow tests assert over the workflow return value. Because Go does not support generic methods, typed result properties should be generic package-level constructors passed to `WithProperty(...)`.

Constructor:

```go
func ResultProperty[T any](name string, check func(TypedRunResult[T]) error) Property
```

Types:

```go
type TypedRunResult[T any] struct {
    RunResult
    Result T
}
```

Example:

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithProperty(tempest.ResultProperty[PaymentResult]("invalid payments never complete",
        func(run tempest.TypedRunResult[PaymentResult]) error {
            input := run.Args[0].(PaymentRequest)
            if input.Amount <= 0 && run.Result.Status == "completed" {
                return fmt.Errorf("invalid payment completed")
            }
            return nil
        })).
    Run()
```

If the workflow returns an error, the result property should not silently pass. For v1, use fail-closed behavior: a non-nil `RunResult.WorkflowError` fails a typed result property before decoding the result. Workflows whose expected behavior is an error should use `RunProperty(...)`, where the check can assert on `run.WorkflowError` directly.

### Trace as diagnostic escape hatch

`Trace` should expose observed simulator data:

```go
type Trace struct {
    ActivityCalls []ActivityCall
    Faults        []FaultRecord
    Events        []EventRecord
}
```

Trace is included in `RunResult` for diagnostics and advanced checks. Documentation should avoid leading with trace-based business examples like “activity X called exactly once.” Those assertions can be useful for runtime behavior or debugging, but they often couple tests to implementation rather than behavior.

### Future property types

The v1 API should leave room for richer property styles:

```go
WithProperty(tempest.ModelProperty(...))
WithProperty(tempest.DifferentialProperty(...))
WithProperty(tempest.HistoryProperty(...))
```

Potential future directions:

- reference-model properties inspired by FoundationDB workloads and Porcupine models
- differential properties comparing workflow output to a simpler implementation
- operation-history consistency checkers for signal/update/multi-workflow scenarios
- campaign properties that evaluate all successful runs together

These are intentionally deferred until the scenario API is stable.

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

A failed run can be reproduced by rerunning the full campaign with the same base seed:

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithSeed(12345).
    WithRuns(100).
    Run()
```

For targeted reproduction, keep or set `WithSeed(...)` to the reported base seed and rerun the failing subtest/run index, for example with `go test -run 'TestPaymentScenario/run-037_seed-...'`. Do not pass the reported derived run seed back to `WithSeed` with `WithRuns(1)`: `WithSeed` accepts the base seed and Tempest will derive again.

A future `WithRunSeed(...)` helper can make targeted reproduction more explicit, but it is not required for the first version.

## Failure Reporting

On failure, Tempest should print a compact report for the failing run:

```text
scenario "payment fault campaign" failed
run index: 37
base seed: 12345
run seed: 987654
workflow: PaymentWorkflow
args: [{Amount:100}]
error: property "invalid payments never complete" failed: invalid payment completed

workflow error: <nil>
workflow result: {Status:completed}

fault history:
  1. tick=3 type=ActivityFailure target=ProcessPayment details="processor unavailable"

recent events:
  1. tick=0 WorkflowStart Workflow execution started
  2. tick=1 Tick Tick 1 processed at 1970-01-01T00:01:00Z
```

The report should include:

- scenario name
- run index
- base seed
- derived run seed
- workflow name
- workflow args
- workflow result or workflow error when available
- simulator/setup/property error
- fault history
- a bounded event history summary
- activity calls only as a diagnostic section, not as the primary correctness signal

The event summary should be bounded to avoid noisy CI output. A tail of recent events is sufficient for the first version.

## Validation and Error Handling

Builder methods should validate what they can immediately and fail through `testing.TB` with helper frames marked:

- nil workflow fails in `NewScenario`
- empty scenario names can fall back to a workflow-derived name
- `WithRuns(0)` or negative runs fail immediately
- nil activities fail immediately when possible
- nil properties fail immediately
- property constructors reject empty names and nil check functions

Registration, workflow validation, workflow execution infrastructure, result decoding, and property errors that require simulator construction are reported inside the relevant subtest with the full failure report. Workflow application errors are reported as `RunResult.WorkflowError` and fail only through the default no-error property or user-provided properties.

Errors should not pass silently. If `Run()` cannot build, execute, or check a scenario run, the owning subtest must fail.

## Package and Example Layout

The documented public API will be the module root package:

```text
.
├── scenario.go
├── properties.go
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
8. `WithProperty(...)` executes run properties after workflow execution.
9. `ResultProperty[T]` decodes typed workflow results and fails closed on workflow errors.
10. workflow application errors are exposed to run properties rather than preemptively failing the harness.
11. scenarios with no properties install a default no-workflow-error property.
12. failure reports include scenario name, run index, base seed, derived run seed, args, workflow result/error, property error, fault history, and recent events.
13. invalid builder and property inputs fail through the test handle.

Because `testing.T` is hard to inspect directly, tests can use a small fake `testing.TB` where possible. Behavior requiring real subtests should be verified with package-level tests that intentionally exercise successful scenarios; failure formatting can be tested through report-building helpers.

## Migration of Documentation

README quick start should be rewritten around `*_test.go` usage. It should emphasize:

- no separate `main` file
- normal `go test` execution
- multi-run campaigns by default
- deterministic seeds for reproduction
- per-run subtest names
- properties as behavioral assertions over workflow results, errors, domain fakes, and future reference models

The examples README files should describe how to run each example with Go test commands and what failure demonstrates, if an example intentionally fails.

## Open Questions Deferred

- Should Tempest eventually support `CollectFailures()` to run all attempts and summarize multiple failures?
- Should targeted reproduction get first-class `WithRunSeed(...)` syntax?
- Should reports support JSON for CI artifact ingestion?
- Should scenario runs support parallel execution when workflows and properties are isolated?
- What is the right shape for first-class model, differential, and operation-history properties?
