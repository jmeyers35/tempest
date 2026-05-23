# Go Test Scenario API Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use /skill:subagent-driven-development (recommended) or /skill:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace Tempest's example-oriented simulator ergonomics with a root-package Go test scenario API that runs multi-seed campaigns as per-run subtests and checks behavioral properties.

**Architecture:** Keep `pkg/simulator` as the implementation engine during this change, but make the module root package (`github.com/jmeyers35/tempest`) the documented user API. The root package owns scenario building, deterministic run seed derivation, property execution, failure reporting, and test-runner integration; it delegates workflow execution and fault behavior to `pkg/simulator`.

**Tech Stack:** Go 1.24, Temporal Go SDK `testsuite.TestWorkflowEnvironment`, `testing.T.Run`, `github.com/stretchr/testify/require`, existing `just` commands.

---

## File Structure

- Create `types.go`: root package aliases and exported wrappers for scenario-facing simulator types.
- Create `seed.go`: deterministic seed derivation helper.
- Create `properties.go`: `Property`, `RunResult`, `TypedRunResult[T]`, `Trace`, `RunProperty`, `ResultProperty[T]`, default no-error property.
- Create `scenario.go`: `Scenario`, builder methods, per-run subtest loop, simulator construction, registration, property execution, fail-fast behavior.
- Create `report.go`: compact failure report formatting.
- Create `scenario_test.go`: root-package tests for builder validation, seed determinism, property execution, result decoding, default no-error behavior, activity behavior integration, and scenario success paths.
- Create `scenario_failfast_test.go`: helper-process tests for failing subtests and fail-fast behavior.
- Modify `pkg/simulator/simulator.go`: expose workflow result/error helpers and copy event history defensively.
- Modify `pkg/simulator/simulator_test.go`: cover new simulator accessors.
- Replace `examples/**/main.go` with `*_test.go` scenario examples.
- Modify `README.md`, `examples/*/README.md`, and `justfile` to document `go test` usage instead of `go run` examples.

Implementation note: the approved spec used `func NewScenario(t testing.TB, workflow any) *Scenario`. `testing.TB` does not expose `Run`, so implementation should define a narrower public interface that includes subtest support:

```go
type ScenarioT interface {
    testing.TB
    Run(name string, f func(*testing.T)) bool
}

func NewScenario(t ScenarioT, workflow any) *Scenario
```

This still accepts normal `*testing.T`, which is the intended user-facing entry point, and preserves per-run subtests.

---

### Task 1: Expose Root Package Types and Deterministic Seed Derivation

**Files:**
- Create: `types.go`
- Create: `seed.go`
- Create: `seed_test.go`

- [ ] **Step 1: Write failing root type and seed tests**

Create `seed_test.go`:

```go
package tempest

import (
    "testing"

    "github.com/stretchr/testify/require"
)

func TestDeriveRunSeedIsDeterministic(t *testing.T) {
    seed := deriveRunSeed(12345, 7)

    require.Equal(t, seed, deriveRunSeed(12345, 7))
}

func TestDeriveRunSeedVariesByRunIndex(t *testing.T) {
    seed0 := deriveRunSeed(12345, 0)
    seed1 := deriveRunSeed(12345, 1)

    require.NotEqual(t, seed0, seed1)
}

func TestDeriveRunSeedVariesByBaseSeed(t *testing.T) {
    seed0 := deriveRunSeed(12345, 0)
    seed1 := deriveRunSeed(67890, 0)

    require.NotEqual(t, seed0, seed1)
}

func TestDefaultConfigIsAvailableFromRootPackage(t *testing.T) {
    config := DefaultConfig()

    require.NotZero(t, config.TickIncrement)
    require.NotZero(t, config.MaxTicks)
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test ./... -run 'TestDeriveRunSeed|TestDefaultConfigIsAvailableFromRootPackage'
```

Expected: FAIL because `deriveRunSeed`, `DefaultConfig`, and root package files do not exist.

- [ ] **Step 3: Add root type aliases**

Create `types.go`:

```go
package tempest

import sim "github.com/jmeyers35/tempest/pkg/simulator"

type ActivityBehavior = sim.ActivityBehavior
type ActivityCall = sim.ActivityCall
type EventRecord = sim.EventRecord
type EventType = sim.EventType
type FaultConfig = sim.FaultConfig
type FaultRecord = sim.FaultRecord
type FaultType = sim.FaultType
type Simulator = sim.Simulator
type SimulatorConfig = sim.SimulatorConfig

const MAX_TICKS = sim.MAX_TICKS

func DefaultConfig() SimulatorConfig {
    return sim.DefaultConfig()
}
```

- [ ] **Step 4: Add deterministic seed derivation**

Create `seed.go`:

```go
package tempest

func deriveRunSeed(baseSeed uint64, runIndex int) uint64 {
    x := baseSeed + 0x9e3779b97f4a7c15 + uint64(runIndex)*0xbf58476d1ce4e5b9
    x ^= x >> 30
    x *= 0xbf58476d1ce4e5b9
    x ^= x >> 27
    x *= 0x94d049bb133111eb
    x ^= x >> 31
    if x == 0 {
        return 0x9e3779b97f4a7c15
    }
    return x
}
```

- [ ] **Step 5: Run test to verify it passes**

Run:

```bash
go test ./... -run 'TestDeriveRunSeed|TestDefaultConfigIsAvailableFromRootPackage'
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add types.go seed.go seed_test.go
git commit -m "feat: expose root tempest types"
```

---

### Task 2: Add Simulator Workflow Result Accessors

**Files:**
- Modify: `pkg/simulator/simulator.go`
- Modify: `pkg/simulator/simulator_test.go`

- [ ] **Step 1: Write failing simulator accessor tests**

Append to `pkg/simulator/simulator_test.go`:

```go
func resultWorkflow(ctx workflow.Context, input string) (string, error) {
    return "result:" + input, nil
}

func TestWorkflowResultDecodesCompletedWorkflowResult(t *testing.T) {
    config := DefaultConfig()
    config.Seed = 123

    sim, err := NewWithConfig(config)
    require.NoError(t, err)
    sim.RegisterWorkflow(resultWorkflow)

    err = sim.Run(resultWorkflow, "payment-1")
    require.NoError(t, err)

    var result string
    require.NoError(t, sim.WorkflowResult(&result))
    require.Equal(t, "result:payment-1", result)
}

func TestWorkflowErrorReturnsCompletedWorkflowError(t *testing.T) {
    config := DefaultConfig()
    config.Seed = 123

    sim, err := NewWithConfig(config)
    require.NoError(t, err)
    sim.RegisterWorkflow(failingWorkflow)

    err = sim.Run(failingWorkflow)
    require.Error(t, err)
    require.Error(t, sim.WorkflowError())
    require.Contains(t, sim.WorkflowError().Error(), "workflow failed intentionally")
}

func TestGetEventHistoryReturnsCopy(t *testing.T) {
    config := DefaultConfig()
    config.Seed = 123

    sim, err := NewWithConfig(config)
    require.NoError(t, err)
    sim.RegisterWorkflow(sleepingWorkflow)

    require.NoError(t, sim.Run(sleepingWorkflow))

    events := sim.GetEventHistory()
    require.NotEmpty(t, events)
    events[0].Details = "mutated by test"

    require.NotEqual(t, "mutated by test", sim.GetEventHistory()[0].Details)
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test ./pkg/simulator -run 'TestWorkflowResult|TestWorkflowError|TestGetEventHistoryReturnsCopy'
```

Expected: FAIL because `WorkflowResult` and `WorkflowError` do not exist, and `GetEventHistory` currently returns the backing slice.

- [ ] **Step 3: Add simulator accessors and copy event history**

In `pkg/simulator/simulator.go`, replace `GetEventHistory` and add methods near the existing getters:

```go
// WorkflowResult decodes the completed workflow result into valuePtr.
func (s *Simulator) WorkflowResult(valuePtr any) error {
    return s.testenv.GetWorkflowResult(valuePtr)
}

// WorkflowError returns the completed workflow error, if any.
func (s *Simulator) WorkflowError() error {
    return s.testenv.GetWorkflowError()
}

// GetEventHistory returns the history of events.
func (s *Simulator) GetEventHistory() []EventRecord {
    events := make([]EventRecord, len(s.eventHistory))
    copy(events, s.eventHistory)
    return events
}
```

Remove the old `GetEventHistory` implementation that returned `s.eventHistory` directly.

- [ ] **Step 4: Run test to verify it passes**

Run:

```bash
go test ./pkg/simulator -run 'TestWorkflowResult|TestWorkflowError|TestGetEventHistoryReturnsCopy'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/simulator/simulator.go pkg/simulator/simulator_test.go
git commit -m "feat: expose simulator workflow outcomes"
```

---

### Task 3: Implement Behavioral Properties

**Files:**
- Create: `properties.go`
- Create: `properties_test.go`

- [ ] **Step 1: Write failing property tests**

Create `properties_test.go`:

```go
package tempest

import (
    "errors"
    "testing"

    "github.com/stretchr/testify/require"
)

func TestRunPropertyExecutesCheck(t *testing.T) {
    called := false
    property := RunProperty("records behavior", func(run RunResult) error {
        called = true
        require.Equal(t, "payment", run.ScenarioName)
        return nil
    })

    err := property.Check(RunResult{ScenarioName: "payment"})

    require.NoError(t, err)
    require.True(t, called)
    require.Equal(t, "records behavior", property.Name())
}

func TestRunPropertyRejectsEmptyName(t *testing.T) {
    require.Panics(t, func() {
        RunProperty("", func(RunResult) error { return nil })
    })
}

func TestRunPropertyRejectsNilCheck(t *testing.T) {
    require.Panics(t, func() {
        RunProperty("records behavior", nil)
    })
}

func TestResultPropertyFailsClosedOnWorkflowError(t *testing.T) {
    property := ResultProperty[string]("result is ok", func(run TypedRunResult[string]) error {
        return nil
    })

    err := property.Check(RunResult{WorkflowError: errors.New("workflow failed")})

    require.Error(t, err)
    require.Contains(t, err.Error(), "workflow failed")
}

func TestResultPropertyDecodesWorkflowResult(t *testing.T) {
    property := ResultProperty[string]("result is ok", func(run TypedRunResult[string]) error {
        require.Equal(t, "approved", run.Result)
        return nil
    })

    run := RunResult{
        workflowResult: func(valuePtr any) error {
            target := valuePtr.(*string)
            *target = "approved"
            return nil
        },
    }

    require.NoError(t, property.Check(run))
}

func TestWorkflowResultRequiresGetter(t *testing.T) {
    var result string

    err := (RunResult{}).WorkflowResult(&result)

    require.Error(t, err)
    require.Contains(t, err.Error(), "workflow result is unavailable")
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test . -run 'TestRunProperty|TestResultProperty|TestWorkflowResultRequiresGetter'
```

Expected: FAIL because property types do not exist.

- [ ] **Step 3: Implement properties**

Create `properties.go`:

```go
package tempest

import (
    "fmt"
)

type Trace struct {
    ActivityCalls []ActivityCall
    Faults        []FaultRecord
    Events        []EventRecord
}

type RunResult struct {
    ScenarioName  string
    RunIndex      int
    BaseSeed      uint64
    Seed          uint64 // derived run seed
    Args          []any
    WorkflowName  string
    WorkflowError error
    Trace         Trace

    workflowResult func(valuePtr any) error
}

func (r RunResult) WorkflowResult(valuePtr any) error {
    if r.workflowResult == nil {
        return fmt.Errorf("workflow result is unavailable")
    }
    return r.workflowResult(valuePtr)
}

type TypedRunResult[T any] struct {
    RunResult
    Result T
}

type Property interface {
    Name() string
    Check(run RunResult) error
}

type propertyFunc struct {
    name  string
    check func(RunResult) error
}

func RunProperty(name string, check func(RunResult) error) Property {
    if name == "" {
        panic("property name must not be empty")
    }
    if check == nil {
        panic("property check must not be nil")
    }
    return propertyFunc{name: name, check: check}
}

func ResultProperty[T any](name string, check func(TypedRunResult[T]) error) Property {
    if check == nil {
        panic("property check must not be nil")
    }
    return RunProperty(name, func(run RunResult) error {
        if run.WorkflowError != nil {
            return fmt.Errorf("workflow returned error before result property %q could run: %w", name, run.WorkflowError)
        }

        var result T
        if err := run.WorkflowResult(&result); err != nil {
            return err
        }

        return check(TypedRunResult[T]{RunResult: run, Result: result})
    })
}

func (p propertyFunc) Name() string {
    return p.name
}

func (p propertyFunc) Check(run RunResult) error {
    return p.check(run)
}

func defaultNoWorkflowErrorProperty() Property {
    return RunProperty("workflow completes without error", func(run RunResult) error {
        if run.WorkflowError != nil {
            return run.WorkflowError
        }
        return nil
    })
}
```

- [ ] **Step 4: Run test to verify it passes**

Run:

```bash
go test . -run 'TestRunProperty|TestResultProperty|TestWorkflowResultRequiresGetter'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add properties.go properties_test.go
git commit -m "feat: add behavioral scenario properties"
```

---

### Task 4: Implement Scenario Builder Validation

**Files:**
- Create: `scenario.go`
- Create: `scenario_test.go`

- [ ] **Step 1: Write failing builder validation tests**

Create `scenario_test.go` with the package, imports, helper workflows, and validation tests:

```go
package tempest

import (
    "context"
    "errors"
    "fmt"
    "testing"
    "time"

    "github.com/stretchr/testify/require"
    "go.temporal.io/sdk/temporal"
    "go.temporal.io/sdk/workflow"
)

type paymentRequest struct {
    Amount int
}

type paymentResult struct {
    Status string
}

func successfulWorkflow(ctx workflow.Context, input paymentRequest) (paymentResult, error) {
    return paymentResult{Status: "completed"}, nil
}

func workflowReturnsError(ctx workflow.Context) error {
    return errors.New("workflow failed")
}

func activityWorkflow(ctx workflow.Context, input string) (string, error) {
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
        StartToCloseTimeout: time.Minute,
        RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
    })

    var result string
    if err := workflow.ExecuteActivity(ctx, "BehaviorActivity", input).Get(ctx, &result); err != nil {
        return "", err
    }
    return result, nil
}

func behaviorActivity(ctx context.Context, input string) (string, error) {
    return "real:" + input, nil
}

func TestNewScenarioRejectsNilWorkflow(t *testing.T) {
    require.Panics(t, func() {
        NewScenario(t, nil)
    })
}

func TestWithRunsRejectsNonPositiveRuns(t *testing.T) {
    require.Panics(t, func() {
        NewScenario(t, successfulWorkflow).WithRuns(0)
    })
}

func TestWithPropertyRejectsNilProperty(t *testing.T) {
    require.Panics(t, func() {
        NewScenario(t, successfulWorkflow).WithProperty(nil)
    })
}

func TestScenarioBuilderStoresConfiguration(t *testing.T) {
    config := DefaultConfig()
    config.TickIncrement = 30 * time.Second

    scenario := NewScenario(t, successfulWorkflow).
        WithName("payment campaign").
        WithSeed(12345).
        WithRuns(3).
        WithArgs(paymentRequest{Amount: 100}).
        WithConfig(config).
        WithProperty(RunProperty("always passes", func(RunResult) error { return nil }))

    require.Equal(t, "payment campaign", scenario.name)
    require.Equal(t, uint64(12345), scenario.seed)
    require.Equal(t, 3, scenario.runs)
    require.Equal(t, 30*time.Second, scenario.config.TickIncrement)
    require.Len(t, scenario.args, 1)
    require.Len(t, scenario.properties, 1)
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test . -run 'TestNewScenario|TestWithRuns|TestWithProperty|TestScenarioBuilderStoresConfiguration'
```

Expected: FAIL because `Scenario` and builder methods do not exist.

- [ ] **Step 3: Implement builder storage and validation**

Create `scenario.go`:

```go
package tempest

import (
    "fmt"
    "reflect"
    "runtime"
    "testing"
    "time"
)

type ScenarioT interface {
    testing.TB
    Run(name string, f func(*testing.T)) bool
}

type activityRegistration struct {
    activity any
}

type activityBehaviorRegistration struct {
    activity any
    behavior ActivityBehavior
}

type Scenario struct {
    t          ScenarioT
    workflow   any
    name       string
    seed       uint64
    runs       int
    args       []any
    config     SimulatorConfig
    hasConfig  bool
    activities []activityRegistration
    behaviors  []activityBehaviorRegistration
    properties []Property
    registers  []func(*Simulator)
}

func NewScenario(t ScenarioT, workflow any) *Scenario {
    t.Helper()
    if workflow == nil {
        panic("workflow must not be nil")
    }

    return &Scenario{
        t:        t,
        workflow: workflow,
        name:     workflowName(workflow),
        runs:     1,
    }
}

func (s *Scenario) WithName(name string) *Scenario {
    s.t.Helper()
    if name == "" {
        panic("scenario name must not be empty")
    }
    s.name = name
    return s
}

func (s *Scenario) WithSeed(seed uint64) *Scenario {
    s.t.Helper()
    s.seed = seed
    return s
}

func (s *Scenario) WithRuns(runs int) *Scenario {
    s.t.Helper()
    if runs <= 0 {
        panic("scenario runs must be greater than zero")
    }
    s.runs = runs
    return s
}

func (s *Scenario) WithArgs(args ...any) *Scenario {
    s.t.Helper()
    s.args = append([]any(nil), args...)
    return s
}

func (s *Scenario) WithConfig(config SimulatorConfig) *Scenario {
    s.t.Helper()
    s.config = config
    s.hasConfig = true
    return s
}

func (s *Scenario) WithActivity(activity any) *Scenario {
    s.t.Helper()
    if activity == nil {
        panic("activity must not be nil")
    }
    s.activities = append(s.activities, activityRegistration{activity: activity})
    return s
}

func (s *Scenario) WithActivityBehavior(activity any, behavior ActivityBehavior) *Scenario {
    s.t.Helper()
    if activity == nil {
        panic("activity must not be nil")
    }
    s.behaviors = append(s.behaviors, activityBehaviorRegistration{activity: activity, behavior: behavior})
    return s
}

func (s *Scenario) WithProperty(property Property) *Scenario {
    s.t.Helper()
    if property == nil {
        panic("property must not be nil")
    }
    s.properties = append(s.properties, property)
    return s
}

func (s *Scenario) WithRegister(register func(*Simulator)) *Scenario {
    s.t.Helper()
    if register == nil {
        panic("register function must not be nil")
    }
    s.registers = append(s.registers, register)
    return s
}

func (s *Scenario) Run() {
    s.t.Helper()
    s.t.Fatalf("scenario Run is implemented in a later task")
}

func workflowName(workflow any) string {
    value := reflect.ValueOf(workflow)
    if !value.IsValid() || value.Kind() != reflect.Func {
        return fmt.Sprintf("%T", workflow)
    }
    if fn := runtime.FuncForPC(value.Pointer()); fn != nil {
        return fn.Name()
    }
    return value.Type().String()
}

func scenarioBaseSeed(seed uint64) uint64 {
    if seed != 0 {
        return seed
    }
    return uint64(time.Now().UnixNano())
}
```

- [ ] **Step 4: Run test to verify it passes**

Run:

```bash
go test . -run 'TestNewScenario|TestWithRuns|TestWithProperty|TestScenarioBuilderStoresConfiguration'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add scenario.go scenario_test.go
git commit -m "feat: add scenario builder"
```

---

### Task 5: Execute Successful Scenarios and Properties

**Files:**
- Modify: `scenario.go`
- Modify: `scenario_test.go`

- [ ] **Step 1: Write failing scenario execution tests**

Append to `scenario_test.go`:

```go
func TestScenarioRunExecutesOneSubtestPerRun(t *testing.T) {
    seen := make([]int, 0)

    NewScenario(t, successfulWorkflow).
        WithSeed(12345).
        WithRuns(3).
        WithArgs(paymentRequest{Amount: 100}).
        WithProperty(RunProperty("record run", func(run RunResult) error {
            seen = append(seen, run.RunIndex)
            require.Equal(t, "completed", decodePaymentResult(t, run).Status)
            return nil
        })).
        Run()

    require.Equal(t, []int{0, 1, 2}, seen)
}

func TestScenarioRunUsesDerivedSeeds(t *testing.T) {
    seen := make([]uint64, 0)

    NewScenario(t, successfulWorkflow).
        WithSeed(12345).
        WithRuns(2).
        WithArgs(paymentRequest{Amount: 100}).
        WithProperty(RunProperty("record seed", func(run RunResult) error {
            seen = append(seen, run.Seed)
            return nil
        })).
        Run()

    require.Equal(t, []uint64{deriveRunSeed(12345, 0), deriveRunSeed(12345, 1)}, seen)
}

func TestScenarioRunInstallsDefaultNoErrorProperty(t *testing.T) {
    NewScenario(t, successfulWorkflow).
        WithSeed(12345).
        WithArgs(paymentRequest{Amount: 100}).
        Run()
}

func TestScenarioRunPropertyCanAssertWorkflowError(t *testing.T) {
    NewScenario(t, workflowReturnsError).
        WithSeed(12345).
        WithProperty(RunProperty("expected workflow error", func(run RunResult) error {
            require.Error(t, run.WorkflowError)
            require.Contains(t, run.WorkflowError.Error(), "workflow failed")
            return nil
        })).
        Run()
}

func decodePaymentResult(t *testing.T, run RunResult) paymentResult {
    t.Helper()
    var result paymentResult
    require.NoError(t, run.WorkflowResult(&result))
    return result
}
```

- [ ] **Step 2: Run test to verify it fails**

Run:

```bash
go test . -run 'TestScenarioRunExecutes|TestScenarioRunUsesDerivedSeeds|TestScenarioRunInstallsDefault|TestScenarioRunPropertyCanAssertWorkflowError'
```

Expected: FAIL because `Run()` still calls `Fatalf` with the message `scenario Run is implemented in a later task`.

- [ ] **Step 3: Implement scenario execution**

Replace the temporary `Run()` in `scenario.go` with:

```go
func (s *Scenario) Run() {
    s.t.Helper()
    baseSeed := scenarioBaseSeed(s.seed)
    properties := s.properties
    if len(properties) == 0 {
        properties = []Property{defaultNoWorkflowErrorProperty()}
    }

    for runIndex := 0; runIndex < s.runs; runIndex++ {
        runIndex := runIndex
        runSeed := deriveRunSeed(baseSeed, runIndex)
        subtestName := fmt.Sprintf("run-%03d_seed-%d", runIndex, runSeed)

        ok := s.t.Run(subtestName, func(t *testing.T) {
            t.Helper()
            runResult, err := s.executeRun(t, runIndex, runSeed)
            if err != nil {
                t.Fatalf("%s", formatFailureReport(runResult, err))
            }

            for _, property := range properties {
                if err := property.Check(runResult); err != nil {
                    wrapped := fmt.Errorf("property %q failed: %w", property.Name(), err)
                    t.Fatalf("%s", formatFailureReport(runResult, wrapped))
                }
            }
        })
        if !ok {
            return
        }
    }
}

func (s *Scenario) executeRun(t *testing.T, runIndex int, runSeed uint64) (RunResult, error) {
    t.Helper()

    config := DefaultConfig()
    if s.hasConfig {
        config = s.config
    }
    config.Seed = runSeed

    simulator, err := sim.NewWithConfig(config)
    if err != nil {
        return s.emptyRunResult(runIndex, runSeed), err
    }

    simulator.RegisterWorkflow(s.workflow)
    for _, activity := range s.activities {
        simulator.RegisterActivity(activity.activity)
    }
    for _, behavior := range s.behaviors {
        if err := simulator.RegisterActivityWithBehavior(behavior.activity, behavior.behavior); err != nil {
            return s.runResultFromSimulator(simulator, runIndex, runSeed), err
        }
    }
    for _, register := range s.registers {
        register(simulator)
    }

    runErr := simulator.Run(s.workflow, s.args...)
    workflowErr := simulator.WorkflowError()
    if runErr != nil && workflowErr == nil {
        return s.runResultFromSimulator(simulator, runIndex, runSeed), runErr
    }

    return s.runResultFromSimulator(simulator, runIndex, runSeed), nil
}

func (s *Scenario) emptyRunResult(runIndex int, runSeed uint64) RunResult {
    return RunResult{
        ScenarioName: s.name,
        RunIndex:     runIndex,
        Seed:         runSeed,
        Args:         append([]any(nil), s.args...),
        WorkflowName: s.name,
    }
}

func (s *Scenario) runResultFromSimulator(simulator *Simulator, runIndex int, runSeed uint64) RunResult {
    result := s.emptyRunResult(runIndex, runSeed)
    result.WorkflowError = simulator.WorkflowError()
    result.Trace = Trace{
        ActivityCalls: simulator.GetActivityCalls(),
        Faults:        simulator.GetFaultHistory(),
        Events:        simulator.GetEventHistory(),
    }
    result.workflowResult = simulator.WorkflowResult
    return result
}
```

Add this import to `scenario.go`:

```go
sim "github.com/jmeyers35/tempest/pkg/simulator"
```

If `workflowName` used the `sim` import in Task 4, keep one import. If it used `runtime`, add `sim` alongside it.

- [ ] **Step 4: Add temporary minimal failure report function**

Create `report.go`:

```go
package tempest

import "fmt"

func formatFailureReport(run RunResult, err error) string {
    return fmt.Sprintf("scenario %q failed\nrun index: %d\nbase seed: %d\nrun seed: %d\nworkflow: %s\nargs: %v\nerror: %v",
        run.ScenarioName,
        run.RunIndex,
        run.BaseSeed,
        run.Seed,
        run.WorkflowName,
        run.Args,
        err,
    )
}
```

- [ ] **Step 5: Run test to verify it passes**

Run:

```bash
go test . -run 'TestScenarioRunExecutes|TestScenarioRunUsesDerivedSeeds|TestScenarioRunInstallsDefault|TestScenarioRunPropertyCanAssertWorkflowError'
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add scenario.go report.go scenario_test.go
git commit -m "feat: run scenarios as subtests"
```

---

### Task 6: Integrate Activity Behavior and Typed Result Properties

**Files:**
- Modify: `scenario_test.go`

- [ ] **Step 1: Write failing integration tests**

Append to `scenario_test.go`:

```go
func TestScenarioRunRegistersActivityBehavior(t *testing.T) {
    NewScenario(t, activityWorkflow).
        WithSeed(12345).
        WithArgs("payment-1").
        WithActivityBehavior(behaviorActivity, ActivityBehavior{
            Name:        "BehaviorActivity",
            ReturnValue: "approved",
        }).
        WithProperty(ResultProperty[string]("returns modeled activity result", func(run TypedRunResult[string]) error {
            require.Equal(t, "approved", run.Result)
            require.Len(t, run.Trace.ActivityCalls, 1)
            require.Equal(t, "BehaviorActivity", run.Trace.ActivityCalls[0].Name)
            return nil
        })).
        Run()
}

func TestScenarioRunRecordsActivityFaultsInTrace(t *testing.T) {
    NewScenario(t, activityWorkflow).
        WithSeed(12345).
        WithArgs("payment-1").
        WithActivityBehavior(behaviorActivity, ActivityBehavior{
            Name:         "BehaviorActivity",
            FailureRate:  1,
            CustomErrors: []error{errors.New("processor unavailable")},
        }).
        WithProperty(RunProperty("workflow observes modeled activity failure", func(run RunResult) error {
            require.Error(t, run.WorkflowError)
            require.Contains(t, run.WorkflowError.Error(), "processor unavailable")
            require.Len(t, run.Trace.ActivityCalls, 1)
            require.Error(t, run.Trace.ActivityCalls[0].Error)
            return nil
        })).
        Run()
}
```

- [ ] **Step 2: Run test to verify current behavior**

Run:

```bash
go test . -run 'TestScenarioRunRegistersActivityBehavior|TestScenarioRunRecordsActivityFaultsInTrace'
```

Expected: If Task 5 registered behavior correctly, PASS. If it fails, the failure should point to missing `RegisterActivityWithBehavior` calls or missing trace population.

- [ ] **Step 3: Fix minimal implementation if needed**

If the tests failed because behavior registrations were not executed, ensure `executeRun` contains exactly this loop before `simulator.Run`:

```go
for _, behavior := range s.behaviors {
    if err := simulator.RegisterActivityWithBehavior(behavior.activity, behavior.behavior); err != nil {
        return s.runResultFromSimulator(simulator, runIndex, runSeed), err
    }
}
```

If the tests failed because trace data was absent, ensure `runResultFromSimulator` sets:

```go
result.Trace = Trace{
    ActivityCalls: simulator.GetActivityCalls(),
    Faults:        simulator.GetFaultHistory(),
    Events:        simulator.GetEventHistory(),
}
```

- [ ] **Step 4: Run test to verify it passes**

Run:

```bash
go test . -run 'TestScenarioRunRegistersActivityBehavior|TestScenarioRunRecordsActivityFaultsInTrace'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add scenario.go scenario_test.go
git commit -m "test: cover scenario activity behavior"
```

---

### Task 7: Implement Rich Failure Reports and Fail-Fast Coverage

**Files:**
- Modify: `report.go`
- Create: `report_test.go`
- Create: `scenario_failfast_test.go`

- [ ] **Step 1: Write failing report tests**

Create `report_test.go`:

```go
package tempest

import (
    "errors"
    "testing"
    "time"

    "github.com/stretchr/testify/require"
)

func TestFormatFailureReportIncludesReproductionDetails(t *testing.T) {
    report := formatFailureReport(RunResult{
        ScenarioName: "payment campaign",
        RunIndex:    37,
        BaseSeed:    12345,
        Seed:        987654,
        WorkflowName: "PaymentWorkflow",
        Args:        []any{paymentRequest{Amount: 100}},
        WorkflowError: errors.New("workflow failed"),
        Trace: Trace{
            ActivityCalls: []ActivityCall{{Name: "ProcessPayment", Args: []any{100}, Latency: 122 * time.Millisecond, Error: errors.New("processor unavailable")}},
            Faults:        []FaultRecord{{Tick: 3, Type: FaultActivityError, Target: "ProcessPayment", Details: "processor unavailable"}},
            Events:        []EventRecord{{Tick: 1, Type: EventTick, Details: "Tick 1 processed"}},
        },
    }, errors.New("property failed"))

    require.Contains(t, report, "scenario \"payment campaign\" failed")
    require.Contains(t, report, "run index: 37")
    require.Contains(t, report, "base seed: 12345")
    require.Contains(t, report, "run seed: 987654")
    require.Contains(t, report, "workflow: PaymentWorkflow")
    require.Contains(t, report, "args: [{100}]")
    require.Contains(t, report, "error: property failed")
    require.Contains(t, report, "workflow error: workflow failed")
    require.Contains(t, report, "activity calls:")
    require.Contains(t, report, "ProcessPayment")
    require.Contains(t, report, "fault history:")
    require.Contains(t, report, "processor unavailable")
    require.Contains(t, report, "recent events:")
}
```

- [ ] **Step 2: Write failing helper-process fail-fast tests**

Create `scenario_failfast_test.go`:

```go
package tempest

import (
    "os"
    "os/exec"
    "strings"
    "testing"

    "github.com/stretchr/testify/require"
)

func TestScenarioFailFastStopsAfterFirstFailingRun(t *testing.T) {
    if os.Getenv("TEMPEST_FAILFAST_HELPER") == "1" {
        TestScenarioFailFastHelper(t)
        return
    }

    cmd := exec.Command(os.Args[0], "-test.run=TestScenarioFailFastStopsAfterFirstFailingRun")
    cmd.Env = append(os.Environ(), "TEMPEST_FAILFAST_HELPER=1")
    output, err := cmd.CombinedOutput()

    require.Error(t, err)
    text := string(output)
    require.Contains(t, text, "run-000_seed-")
    require.NotContains(t, text, "run-001_seed-")
    require.Contains(t, text, "property \"fails first run\" failed")
}

func TestScenarioFailFastHelper(t *testing.T) {
    if os.Getenv("TEMPEST_FAILFAST_HELPER") != "1" {
        t.Skip("helper test only runs in subprocess")
    }

    NewScenario(t, successfulWorkflow).
        WithSeed(12345).
        WithRuns(3).
        WithArgs(paymentRequest{Amount: 100}).
        WithProperty(RunProperty("fails first run", func(run RunResult) error {
            if run.RunIndex == 0 {
                return strings.ErrTooLarge
            }
            return nil
        })).
        Run()
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run:

```bash
go test . -run 'TestFormatFailureReportIncludesReproductionDetails|TestScenarioFailFastStopsAfterFirstFailingRun'
```

Expected: FAIL because `formatFailureReport` is too minimal; fail-fast may also fail if later subtests are still launched after failure.

- [ ] **Step 4: Implement rich report formatting**

Replace `report.go` with:

```go
package tempest

import (
    "fmt"
    "strings"
)

const maxRecentEvents = 10

func formatFailureReport(run RunResult, err error) string {
    var b strings.Builder
    fmt.Fprintf(&b, "scenario %q failed\n", run.ScenarioName)
    fmt.Fprintf(&b, "run index: %d\n", run.RunIndex)
    fmt.Fprintf(&b, "base seed: %d\n", run.BaseSeed)
    fmt.Fprintf(&b, "run seed: %d\n", run.Seed)
    fmt.Fprintf(&b, "workflow: %s\n", run.WorkflowName)
    fmt.Fprintf(&b, "args: %v\n", run.Args)
    fmt.Fprintf(&b, "error: %v\n", err)
    fmt.Fprintf(&b, "\nworkflow error: %v\n", run.WorkflowError)

    if len(run.Trace.ActivityCalls) > 0 {
        b.WriteString("\nactivity calls:\n")
        for i, call := range run.Trace.ActivityCalls {
            fmt.Fprintf(&b, "  %d. %s args=%v latency=%v result=%v error=%v\n", i+1, call.Name, call.Args, call.Latency, call.Result, call.Error)
        }
    }

    if len(run.Trace.Faults) > 0 {
        b.WriteString("\nfault history:\n")
        for i, fault := range run.Trace.Faults {
            fmt.Fprintf(&b, "  %d. tick=%d type=%s target=%s details=%q\n", i+1, fault.Tick, fault.Type.String(), fault.Target, fault.Details)
        }
    }

    events := run.Trace.Events
    if len(events) > maxRecentEvents {
        events = events[len(events)-maxRecentEvents:]
    }
    if len(events) > 0 {
        b.WriteString("\nrecent events:\n")
        for i, event := range events {
            fmt.Fprintf(&b, "  %d. tick=%d %s %s\n", i+1, event.Tick, event.Type.String(), event.Details)
        }
    }

    return b.String()
}
```

- [ ] **Step 5: Ensure fail-fast stops launching later runs**

If the helper-process test fails because run 1 appears, ensure `Run()` checks the boolean returned by `t.Run`:

```go
ok := s.t.Run(subtestName, func(t *testing.T) {
    // run body
})
if !ok {
    return
}
```

- [ ] **Step 6: Run tests to verify they pass**

Run:

```bash
go test . -run 'TestFormatFailureReportIncludesReproductionDetails|TestScenarioFailFastStopsAfterFirstFailingRun'
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add report.go report_test.go scenario_failfast_test.go scenario.go
git commit -m "feat: report scenario failures"
```

---

### Task 8: Replace Basic Example With Go Test Scenario

**Files:**
- Delete: `examples/basic/main.go`
- Create: `examples/basic/basic_test.go`
- Modify: `examples/basic/README.md`

- [ ] **Step 1: Write the example test**

Create `examples/basic/basic_test.go`:

```go
package main

import (
    "fmt"
    "testing"

    "github.com/jmeyers35/tempest"
)

func TestLongBankTransactionScenario(t *testing.T) {
    tempest.NewScenario(t, (&Workflow{}).DoALongBankTransaction).
        WithName("long bank transaction remains valid").
        WithSeed(12141997).
        WithRuns(10).
        WithProperty(tempest.RunProperty("workflow should not overdraw the account", func(run tempest.RunResult) error {
            if run.WorkflowError == nil {
                return nil
            }
            return fmt.Errorf("workflow failed under scenario: %w", run.WorkflowError)
        })).
        Run()
}
```

- [ ] **Step 2: Remove the executable main**

Run:

```bash
rm examples/basic/main.go
```

- [ ] **Step 3: Run the example test**

Run:

```bash
go test ./examples/basic
```

Expected: The command should compile and then either PASS or fail with a Tempest property report if the example intentionally demonstrates a broken workflow. If it fails intentionally, ensure the README says so.

- [ ] **Step 4: Update `examples/basic/README.md`**

Replace the file with:

```markdown
# Basic Tempest Example

This example demonstrates running a Tempest scenario through the normal Go test runner.

## What it shows

- A workflow under deterministic simulation
- A multi-run scenario campaign
- Per-run Go subtests
- Behavioral property reporting

## Files

- `workflow.go` - A simple workflow that modifies account balance
- `basic_test.go` - Tempest scenario setup and properties

## How to run

```bash
go test ./examples/basic
```

## Key concepts

- No separate `main.go` is required.
- Scenarios run in CI with ordinary `go test` commands.
- Seeds make failures reproducible.
- Properties assert behavior rather than implementation call counts.
```

- [ ] **Step 5: Commit**

```bash
git add examples/basic/basic_test.go examples/basic/README.md
git rm examples/basic/main.go
git commit -m "docs: convert basic example to go test"
```

---

### Task 9: Replace Fault Injection, Payment, and Race Examples

**Files:**
- Delete: `examples/fault-injection/main.go`
- Delete: `examples/payment-processing/main.go`
- Delete: `examples/race-condition/main.go`
- Create: `examples/fault-injection/fault_injection_test.go`
- Create: `examples/payment-processing/payment_processing_test.go`
- Create: `examples/race-condition/race_condition_test.go`
- Modify: `examples/fault-injection/README.md`
- Modify: `examples/payment-processing/README.md`
- Modify: `examples/race-condition/README.md`
- Modify: `examples/README.md`

- [ ] **Step 1: Create fault-injection scenario test**

Create `examples/fault-injection/fault_injection_test.go` by translating the old `main.go` setup into a test. Use this structure:

```go
package main

import (
    "errors"
    "testing"
    "time"

    "github.com/jmeyers35/tempest"
)

func TestPaymentFaultInjectionScenario(t *testing.T) {
    wf := &PaymentWorkflow{}
    activities := &PaymentActivities{}

    tempest.NewScenario(t, wf.ProcessPayment).
        WithName("payment fault injection").
        WithSeed(42).
        WithRuns(25).
        WithConfig(tempest.SimulatorConfig{
            Seed:              42,
            TickIncrement:     time.Minute,
            MaxTicks:          200,
            EnableEventJitter: true,
        }).
        WithActivityBehavior(activities.ValidateCustomer, tempest.ActivityBehavior{Name: "ValidateCustomer", ReturnValue: true, MinLatency: 25 * time.Millisecond, MaxLatency: 75 * time.Millisecond}).
        WithActivityBehavior(activities.ReserveFunds, tempest.ActivityBehavior{Name: "ReserveFunds", ReturnValue: "reservation_12345", MinLatency: 50 * time.Millisecond, MaxLatency: 150 * time.Millisecond}).
        WithActivityBehavior(activities.ProcessCharge, tempest.ActivityBehavior{Name: "ProcessCharge", ReturnValue: "charge_12345", MinLatency: 100 * time.Millisecond, MaxLatency: 250 * time.Millisecond, CustomErrors: []error{errors.New("payment processor unavailable")}}).
        WithActivityBehavior(activities.ReleaseReservation, tempest.ActivityBehavior{Name: "ReleaseReservation", ErrorOnly: true}).
        WithActivityBehavior(activities.SendCustomerNotification, tempest.ActivityBehavior{Name: "SendCustomerNotification", ErrorOnly: true}).
        WithActivityBehavior(activities.SendMerchantNotification, tempest.ActivityBehavior{Name: "SendMerchantNotification", ErrorOnly: true}).
        WithActivityBehavior(activities.UpdateMerchantAccount, tempest.ActivityBehavior{Name: "UpdateMerchantAccount", ReturnValue: true}).
        WithRegister(func(sim *tempest.Simulator) {
            sim.InjectActivityFault("ProcessCharge", errors.New("bank API temporarily unavailable"))
            _ = sim.InjectNetworkDelay("database_connection", 2*time.Second)
        }).
        WithProperty(tempest.RunProperty("payment reaches a known status", func(run tempest.RunResult) error {
            switch wf.State.PaymentStatus {
            case "", "pending", "completed", "failed", "validation_failed", "charge_failed":
                return nil
            default:
                return errors.New("payment reached unknown status: " + wf.State.PaymentStatus)
            }
        })).
        Run()
}
```

- [ ] **Step 2: Create payment-processing scenario test**

Create `examples/payment-processing/payment_processing_test.go`:

```go
package main

import (
    "fmt"
    "testing"
    "time"

    "github.com/jmeyers35/tempest"
)

func TestPaymentProcessingScenario(t *testing.T) {
    wf := &PaymentWorkflow{}
    activities := &PaymentActivities{}

    tempest.NewScenario(t, wf.ProcessPayment).
        WithName("payment processing completes").
        WithSeed(99).
        WithRuns(25).
        WithConfig(tempest.SimulatorConfig{
            Seed:          99,
            TickIncrement: time.Minute,
            MaxTicks:      200,
        }).
        WithActivityBehavior(activities.ValidateCustomer, tempest.ActivityBehavior{Name: "ValidateCustomer", ReturnValue: true}).
        WithActivityBehavior(activities.ReserveFunds, tempest.ActivityBehavior{Name: "ReserveFunds", ReturnValue: "reservation_12345"}).
        WithActivityBehavior(activities.ProcessCharge, tempest.ActivityBehavior{Name: "ProcessCharge", ReturnValue: "charge_12345"}).
        WithActivityBehavior(activities.ReleaseReservation, tempest.ActivityBehavior{Name: "ReleaseReservation", ErrorOnly: true}).
        WithActivityBehavior(activities.SendCustomerNotification, tempest.ActivityBehavior{Name: "SendCustomerNotification", ErrorOnly: true}).
        WithActivityBehavior(activities.SendMerchantNotification, tempest.ActivityBehavior{Name: "SendMerchantNotification", ErrorOnly: true}).
        WithActivityBehavior(activities.UpdateMerchantAccount, tempest.ActivityBehavior{Name: "UpdateMerchantAccount", ReturnValue: true}).
        WithProperty(tempest.ResultProperty[*PaymentResult]("successful payment has terminal success result", func(run tempest.TypedRunResult[*PaymentResult]) error {
            if run.Result == nil {
                return fmt.Errorf("payment result was nil")
            }
            if !run.Result.Success {
                return fmt.Errorf("payment did not succeed: %s", run.Result.Message)
            }
            if run.Result.ChargeID == "" {
                return fmt.Errorf("successful payment did not include a charge id")
            }
            if wf.State.PaymentStatus != "completed" {
                return fmt.Errorf("payment status = %q, want completed", wf.State.PaymentStatus)
            }
            return nil
        })).
        Run()
}
```

- [ ] **Step 3: Create race-condition scenario test**

Create `examples/race-condition/race_condition_test.go`:

```go
package main

import (
    "fmt"
    "testing"

    "github.com/jmeyers35/tempest"
)

func TestOrderBatchScenarioKeepsInventoryNonNegative(t *testing.T) {
    activities := &OrderActivities{}
    batch := &OrderBatchProcessor{}
    orders := []OrderRequest{
        {OrderID: "order-1", ProductID: "laptop", Quantity: 2, Amount: 2000, CustomerID: "customer-1"},
        {OrderID: "order-2", ProductID: "laptop", Quantity: 3, Amount: 3000, CustomerID: "customer-2"},
        {OrderID: "order-3", ProductID: "mouse", Quantity: 5, Amount: 100, CustomerID: "customer-3"},
    }

    tempest.NewScenario(t, batch.ProcessBatchOrders).
        WithName("batch orders preserve inventory").
        WithSeed(2024).
        WithRuns(25).
        WithArgs(orders).
        WithRegister(func(sim *tempest.Simulator) {
            GlobalInventory = &InventorySystem{
                inventory: map[string]int{
                    "laptop":   10,
                    "mouse":    50,
                    "keyboard": 25,
                    "monitor":  15,
                },
                reservations: make(map[string]int),
            }
        }).
        WithActivity(activities.CheckInventory).
        WithActivity(activities.ReserveItems).
        WithActivity(activities.ProcessPayment).
        WithActivity(activities.FulfillOrder).
        WithActivity(activities.CancelReservation).
        WithProperty(tempest.RunProperty("inventory never becomes negative", func(run tempest.RunResult) error {
            if run.WorkflowError != nil {
                return run.WorkflowError
            }
            for productID, status := range GlobalInventory.GetStatus() {
                if status.Available < 0 {
                    return fmt.Errorf("product %s available inventory is negative: %+v", productID, status)
                }
                if status.Reserved < 0 {
                    return fmt.Errorf("product %s reserved inventory is negative: %+v", productID, status)
                }
            }
            return nil
        })).
        Run()
}
```

- [ ] **Step 4: Remove old main files**

Run:

```bash
rm examples/fault-injection/main.go
rm examples/payment-processing/main.go
rm examples/race-condition/main.go
```

- [ ] **Step 5: Run example tests**

Run:

```bash
go test ./examples/...
```

Expected: PASS if all examples are now non-failing scenarios. If any example intentionally demonstrates a failure, keep it out of `go test ./examples/...` by renaming the failing demonstration or converting it to assert the failure as expected.

- [ ] **Step 6: Update example READMEs**

For each example README, replace `go run ...` instructions with the exact command for that example:

```bash
go test ./examples/basic
go test ./examples/fault-injection
go test ./examples/payment-processing
go test ./examples/race-condition
```

In `examples/README.md`, replace all `just example-*` and `go run` instructions with:

```bash
go test ./examples/...
```

- [ ] **Step 7: Commit**

```bash
git add examples
git rm examples/fault-injection/main.go examples/payment-processing/main.go examples/race-condition/main.go
git commit -m "docs: convert examples to go test scenarios"
```

---

### Task 10: Update README and Justfile

**Files:**
- Modify: `README.md`
- Modify: `justfile`

- [ ] **Step 1: Rewrite README quick start around `go test`**

In `README.md`, replace the current `package main` quick start with this `*_test.go` style example:

```go
package payment_test

import (
    "fmt"
    "testing"
    "time"

    "github.com/jmeyers35/tempest"
    "go.temporal.io/sdk/workflow"
)

func PaymentWorkflow(ctx workflow.Context, amount int) (PaymentResult, error) {
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
        StartToCloseTimeout: time.Minute,
    })

    var result PaymentResult
    if err := workflow.ExecuteActivity(ctx, ProcessPayment, amount).Get(ctx, &result); err != nil {
        return PaymentResult{}, err
    }
    return result, nil
}

type PaymentResult struct {
    Status string
}

func TestPaymentScenario(t *testing.T) {
    tempest.NewScenario(t, PaymentWorkflow).
        WithName("payment fault campaign").
        WithSeed(12345).
        WithRuns(100).
        WithArgs(100).
        WithActivityBehavior(ProcessPayment, tempest.ActivityBehavior{
            Name:        "ProcessPayment",
            ReturnValue: PaymentResult{Status: "completed"},
            FailureRate: 0.05,
            TimeoutRate: 0.02,
        }).
        WithProperty(tempest.ResultProperty[PaymentResult]("payment reaches terminal status", func(run tempest.TypedRunResult[PaymentResult]) error {
            switch run.Result.Status {
            case "completed", "failed":
                return nil
            default:
                return fmt.Errorf("unexpected payment status %q", run.Result.Status)
            }
        })).
        Run()
}
```

Also update feature descriptions to say properties, not invariants, are the primary scenario checks.

- [ ] **Step 2: Update Justfile example commands**

Replace the example targets in `justfile` with:

```make
# Run basic example
example-basic:
    go test ./examples/basic

# Run payment processing example
example-payment:
    go test ./examples/payment-processing

# Run fault injection example
example-fault:
    go test ./examples/fault-injection

# Run race condition example
example-race:
    go test ./examples/race-condition

# Run all examples
examples:
    go test ./examples/...
```

Keep `build`, `test`, `tidy`, `fmt`, `vet`, and `check` targets unchanged.

- [ ] **Step 3: Run docs/example commands**

Run:

```bash
go test ./examples/...
```

Expected: PASS.

Run:

```bash
just examples
```

Expected: PASS and executes `go test ./examples/...`.

- [ ] **Step 4: Commit**

```bash
git add README.md justfile
git commit -m "docs: document go test scenario api"
```

---

### Task 11: Final Verification and Cleanup

**Files:**
- Modify only files needed to fix verification failures.

- [ ] **Step 1: Run format**

Run:

```bash
go fmt ./...
```

Expected: command exits 0 and formats all Go files.

- [ ] **Step 2: Run vet**

Run:

```bash
go vet ./...
```

Expected: PASS.

- [ ] **Step 3: Run full test suite**

Run:

```bash
go test ./...
```

Expected: PASS.

- [ ] **Step 4: Run just check**

Run:

```bash
just check
```

Expected: PASS. This repository's `just check` runs `go fmt ./...`, `go vet ./...`, and `go test ./...`.

- [ ] **Step 5: Inspect git status**

Run:

```bash
git status --short
```

Expected: only intentional source, docs, and example changes are present. The existing untracked `.gitignore` may remain if it was present before implementation and unrelated to this work.

- [ ] **Step 6: Commit final fixes if any**

If verification required fixes, commit them:

```bash
git add <fixed-files>
git commit -m "chore: verify scenario api"
```

If no fixes were needed, do not create an empty commit.

---

## Self-Review

- Spec coverage: The plan covers root package scenario API, per-run subtests, fail-fast, derived seeds, behavioral properties, typed result properties, diagnostic trace, failure reporting, replacement examples, README, and verification.
- Red-flag scan: No unfilled sections remain. Task 9 gives exact target files, commands, and property style; the implementer must read the existing example workflow/activity files because their APIs are domain-specific.
- Type consistency: The plan consistently uses `ScenarioT`, `Scenario`, `Property`, `RunResult`, `TypedRunResult[T]`, `Trace`, `RunProperty`, `ResultProperty[T]`, and root aliases for simulator types.
