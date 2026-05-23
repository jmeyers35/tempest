# Explicit Activity Fault Injection Implementation Plan

> **Current status:** The latency portions of this historical plan were superseded by `docs/superpowers/specs/2026-05-23-virtual-time-activity-latency-design.md` and `docs/superpowers/plans/2026-05-23-virtual-time-activity-latency.md`. `ActivityBehavior.MinLatency` and `ActivityBehavior.MaxLatency` now delay activity completion in Temporal test virtual time for supported modeled behavior.

> **For agentic workers:** REQUIRED SUB-SKILL: Use /skill:subagent-driven-development (recommended) or /skill:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make Tempest's explicit activity fault-injection API actually apply failures, timeouts, manual faults, static returns, simulated latency metadata, and activity call recording while staying compatible with upstream `go.temporal.io/sdk v1.44.0`.

**Architecture:** `RegisterActivityWithBehavior` will register activities by explicit behavior name, store behavior metadata, and defer `OnActivity` mock installation until `Run` so multiple activities can be registered before Temporal mock setup begins. The mock replacement will be generated with `reflect.MakeFunc` using the original activity signature and will apply behavior decisions in a deterministic order using the simulator RNG.

**Tech Stack:** Go, Temporal Go SDK `testsuite.TestWorkflowEnvironment`, `testify/require`, Temporal `temporal.NewTimeoutError`, Go reflection.

---

## File Structure

- Modify: `pkg/simulator/simulator.go`
  - Add behavior activity implementation storage.
  - Defer behavior mock setup until `Run`.
  - Generate signature-preserving activity replacements.
  - Record activity calls safely.
  - Apply manual faults, timeouts, failures, static returns, and real activity fallback.
- Modify: `pkg/simulator/simulator_test.go`
  - Add small workflow/activity fixtures for behavior registration tests.
  - Add red/green tests for failure, manual fault, timeout, static success, and latency metadata.
- Modify: `README.md`
  - Describe supported explicit activity behavior honestly.
  - Clarify simulated latency is metadata, not virtual-time sleep.
- Modify: `examples/fault-injection/README.md`
  - Update example explanation to the supported explicit behavior pattern.
- Modify: `examples/fault-injection/main.go`
  - Register example activities via `RegisterActivityWithBehavior`.
  - Inject a manual fault for a real registered activity name.
  - Print activity call history.

---

### Task 1: Add failing behavior tests

**Files:**
- Modify: `pkg/simulator/simulator_test.go`

- [ ] **Step 1: Add imports for activity fixtures and timeout assertions**

Update the import block in `pkg/simulator/simulator_test.go` to include `context` and `go.temporal.io/sdk/temporal`:

```go
import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)
```

- [ ] **Step 2: Add workflow and activity fixtures**

Add these fixtures after `loopingSleepWorkflow`:

```go
func behaviorActivityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: 1,
		},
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
```

- [ ] **Step 3: Add failure behavior test**

Add this test after `TestRunReturnsWorkflowError`:

```go
func TestRegisterActivityWithBehaviorInjectsFailureAndRecordsCall(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:         "BehaviorActivity",
		FailureRate:  1,
		CustomErrors: []error{errors.New("simulated processor failure")},
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulated processor failure")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "BehaviorActivity", calls[0].Name)
	require.Equal(t, []any{"payment-1"}, calls[0].Args)
	require.Error(t, calls[0].Error)
	require.Contains(t, calls[0].Error.Error(), "simulated processor failure")
}
```

- [ ] **Step 4: Add manual fault behavior test**

Add this test after the failure behavior test:

```go
func TestRegisterActivityWithBehaviorAppliesManualActivityFault(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "ok",
	})
	require.NoError(t, err)
	sim.InjectActivityFault("BehaviorActivity", errors.New("bank API unavailable"))

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "bank API unavailable")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Error(t, calls[0].Error)
}
```

- [ ] **Step 5: Add timeout behavior test**

Add this test after the manual fault behavior test:

```go
func TestRegisterActivityWithBehaviorInjectsTimeout(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		TimeoutRate: 1,
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulated activity timeout")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Error(t, calls[0].Error)
	require.True(t, temporal.IsTimeoutError(calls[0].Error))
}
```

- [ ] **Step 6: Add static success and latency test**

Add this test after the timeout behavior test:

```go
func TestRegisterActivityWithBehaviorReturnsStaticValueAndRecordsLatency(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  10 * time.Millisecond,
		MaxLatency:  20 * time.Millisecond,
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.NoError(t, err)

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "approved", calls[0].Result)
	require.NoError(t, calls[0].Error)
	require.GreaterOrEqual(t, calls[0].Latency, 10*time.Millisecond)
	require.LessOrEqual(t, calls[0].Latency, 20*time.Millisecond)
}
```

- [ ] **Step 7: Format tests**

Run:

```bash
gofmt -w pkg/simulator/simulator_test.go
```

Expected: command exits 0.

- [ ] **Step 8: Verify the new tests fail before implementation**

Run:

```bash
go test ./pkg/simulator -run TestRegisterActivityWithBehavior
```

Expected: FAIL. The existing implementation either panics because the behavior name is not registered as an activity name, or fails assertions because faults/calls are not applied.

---

### Task 2: Implement behavior-aware activity replacements

**Files:**
- Modify: `pkg/simulator/simulator.go`

- [ ] **Step 1: Add required imports**

Update the import block in `pkg/simulator/simulator.go` to include the new packages and aliases:

```go
import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"sync"
	"time"

	"github.com/stretchr/testify/mock"
	enumspb "go.temporal.io/api/enums/v1"
	sdkactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)
```

- [ ] **Step 2: Extend `Simulator` activity fields**

Replace the current activity management fields:

```go
	// Activity management
	activityBehaviors map[string]ActivityBehavior
	activityCalls     []ActivityCall
```

with:

```go
	// Activity management
	activityBehaviors       map[string]ActivityBehavior
	activityImplementations map[string]any
	activityMocksSetup      bool
	activityCalls           []ActivityCall
	activityCallsMu         sync.Mutex
```

- [ ] **Step 3: Initialize the new activity map**

In `NewWithConfig`, replace:

```go
		activityBehaviors: make(map[string]ActivityBehavior),
		activityCalls:     make([]ActivityCall, 0),
```

with:

```go
		activityBehaviors:       make(map[string]ActivityBehavior),
		activityImplementations: make(map[string]any),
		activityCalls:           make([]ActivityCall, 0),
```

- [ ] **Step 4: Change `RegisterActivityWithBehavior` to register by behavior name and defer mock setup**

Replace the body after signature validation with this code:

```go
	activityType := reflect.TypeOf(activity)
	if err := s.validateActivityReturns(behavior.Name, activityType); err != nil {
		return err
	}

	// Register behavior for simulation.
	s.activityBehaviors[behavior.Name] = behavior
	s.activityImplementations[behavior.Name] = activity
	s.activityMocksSetup = false

	// Register the activity under the behavior name. This allows workflows to call
	// string activity names that differ from the Go function name while still using
	// the upstream SDK's public test-environment mocking seam. The matching mock is
	// installed later, immediately before Run, so callers can register multiple
	// behavior activities before any OnActivity calls are created.
	s.testenv.RegisterActivityWithOptions(activity, sdkactivity.RegisterOptions{Name: behavior.Name})

	return nil
```

The beginning of the function must still validate that `behavior.Name` is non-empty and that `validateActivitySignature` succeeds.

- [ ] **Step 5: Add deferred mock setup method**

Add this method after `SetTickDuration`:

```go
func (s *Simulator) setupActivityBehaviorMocks() error {
	if s.activityMocksSetup {
		return nil
	}

	for activityName, behavior := range s.activityBehaviors {
		activity := s.activityImplementations[activityName]
		if activity == nil {
			return fmt.Errorf("missing activity implementation for %s", activityName)
		}
		if err := s.setupDynamicActivityMock(activityName, behavior, activity); err != nil {
			return fmt.Errorf("failed to setup activity mock for %s: %w", activityName, err)
		}
	}

	s.activityMocksSetup = true
	return nil
}
```

- [ ] **Step 6: Call deferred mock setup from `Run`**

In `Run`, after workflow input validation and before resetting per-run state, add:

```go
	if err := s.setupActivityBehaviorMocks(); err != nil {
		return err
	}
```

The top of `Run` should become:

```go
func (s *Simulator) Run(wf any, input ...any) error {
	if err := s.validateWorkflowInputs(wf, input); err != nil {
		return fmt.Errorf("workflow validation failed: %w", err)
	}

	if err := s.setupActivityBehaviorMocks(); err != nil {
		return err
	}

	s.ticks = 0
```

- [ ] **Step 7: Reset activity call history per run**

In `Run`, after resetting `eventHistory`, add:

```go
	s.activityCallsMu.Lock()
	s.activityCalls = s.activityCalls[:0]
	s.activityCallsMu.Unlock()
```

- [ ] **Step 8: Replace `setupDynamicActivityMock` and `GetActivityCalls` implementation**

Replace the existing `setupDynamicActivityMock` function and `GetActivityCalls` function with the following complete implementation:

```go
// setupDynamicActivityMock creates a type-safe mock based on the activity signature.
func (s *Simulator) setupDynamicActivityMock(activityName string, behavior ActivityBehavior, activity any) error {
	activityType := reflect.TypeOf(activity)
	if err := s.validateActivityReturns(activityName, activityType); err != nil {
		return err
	}

	// Create mock arguments based on function signature.
	mockArgs := make([]any, activityType.NumIn())
	for i := range mockArgs {
		mockArgs[i] = mock.Anything
	}

	replacement := reflect.MakeFunc(activityType, func(args []reflect.Value) []reflect.Value {
		call := ActivityCall{
			Name:      activityName,
			Args:      activityArgs(args),
			Timestamp: s.testenv.Now().UTC(),
			Latency:   s.simulatedActivityLatency(behavior),
		}

		returns := s.activityBehaviorReturns(activityName, behavior, activity, args, &call)
		s.recordActivityCall(call)
		return returns
	})

	call := s.testenv.OnActivity(activityName, mockArgs...)
	call.Return(replacement.Interface())

	return nil
}

func (s *Simulator) validateActivityReturns(activityName string, activityType reflect.Type) error {
	numOut := activityType.NumOut()
	if numOut == 0 {
		return fmt.Errorf("activity %s must return at least error", activityName)
	}

	if !activityType.Out(numOut - 1).Implements(reflect.TypeOf((*error)(nil)).Elem()) {
		return fmt.Errorf("activity %s must return error as last return value", activityName)
	}

	return nil
}

func activityArgs(args []reflect.Value) []any {
	if len(args) <= 1 {
		return nil
	}

	activityArgs := make([]any, 0, len(args)-1)
	for _, arg := range args[1:] {
		activityArgs = append(activityArgs, arg.Interface())
	}
	return activityArgs
}

func (s *Simulator) simulatedActivityLatency(behavior ActivityBehavior) time.Duration {
	if behavior.MinLatency == 0 && behavior.MaxLatency == 0 {
		return 0
	}
	return s.RandomDuration(behavior.MinLatency, behavior.MaxLatency)
}

func (s *Simulator) activityBehaviorReturns(activityName string, behavior ActivityBehavior, activity any, args []reflect.Value, call *ActivityCall) []reflect.Value {
	activityType := reflect.TypeOf(activity)

	if err := s.faultInjector.GetActivityFault(activityName); err != nil {
		call.Error = err
		return errorActivityReturns(activityType, err)
	}

	if behavior.ShouldPanic {
		panic(fmt.Sprintf("simulated panic in activity %s", activityName))
	}

	if behavior.TimeoutRate > 0 && s.Random() < behavior.TimeoutRate {
		err := temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, errors.New("simulated activity timeout"))
		call.Error = err
		s.faultInjector.recordFault(FaultActivityTimeout, activityName, "Simulated activity timeout")
		return errorActivityReturns(activityType, err)
	}

	if behavior.FailureRate > 0 && s.Random() < behavior.FailureRate {
		err := s.activityFailureError(behavior)
		call.Error = err
		s.faultInjector.recordFault(FaultActivityError, activityName, fmt.Sprintf("Simulated activity failure: %v", err))
		return errorActivityReturns(activityType, err)
	}

	if behavior.ReturnValue != nil || behavior.ErrorOnly {
		returns := successActivityReturns(activityType, behavior.ReturnValue)
		call.Result = activityResult(returns)
		return returns
	}

	returns := reflect.ValueOf(activity).Call(args)
	call.Result = activityResult(returns)
	if err := returnedError(returns); err != nil {
		call.Error = err
	}
	return returns
}

func (s *Simulator) activityFailureError(behavior ActivityBehavior) error {
	if len(behavior.CustomErrors) == 0 {
		return errors.New("simulated activity failure")
	}
	return behavior.CustomErrors[s.RandomInt(len(behavior.CustomErrors))]
}

func successActivityReturns(activityType reflect.Type, returnValue any) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = valueForReturn(activityType.Out(i), returnValue)
	}
	returns[numOut-1] = reflect.Zero(activityType.Out(numOut - 1))
	return returns
}

func errorActivityReturns(activityType reflect.Type, err error) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = reflect.Zero(activityType.Out(i))
	}
	returns[numOut-1] = reflect.ValueOf(err)
	return returns
}

func valueForReturn(returnType reflect.Type, returnValue any) reflect.Value {
	if returnValue == nil {
		return reflect.Zero(returnType)
	}

	value := reflect.ValueOf(returnValue)
	if value.Type().AssignableTo(returnType) {
		return value
	}
	if value.Type().ConvertibleTo(returnType) {
		return value.Convert(returnType)
	}
	return reflect.Zero(returnType)
}

func activityResult(returns []reflect.Value) any {
	if len(returns) <= 1 {
		return nil
	}
	return returns[0].Interface()
}

func returnedError(returns []reflect.Value) error {
	if len(returns) == 0 {
		return nil
	}

	last := returns[len(returns)-1]
	if last.IsNil() {
		return nil
	}
	return last.Interface().(error)
}

func (s *Simulator) recordActivityCall(call ActivityCall) {
	s.activityCallsMu.Lock()
	defer s.activityCallsMu.Unlock()
	s.activityCalls = append(s.activityCalls, call)
}

// GetActivityCalls returns the history of activity calls.
func (s *Simulator) GetActivityCalls() []ActivityCall {
	s.activityCallsMu.Lock()
	defer s.activityCallsMu.Unlock()

	calls := make([]ActivityCall, len(s.activityCalls))
	copy(calls, s.activityCalls)
	return calls
}
```

- [ ] **Step 9: Format simulator implementation**

Run:

```bash
gofmt -w pkg/simulator/simulator.go
```

Expected: command exits 0.

- [ ] **Step 10: Verify targeted tests pass**

Run:

```bash
go test ./pkg/simulator -run TestRegisterActivityWithBehavior
```

Expected: PASS.

- [ ] **Step 11: Commit simulator behavior implementation**

Run:

```bash
git add pkg/simulator/simulator.go pkg/simulator/simulator_test.go
git commit -m "feat: apply explicit activity fault behavior"
```

Expected: commit succeeds.

---

### Task 3: Update fault-injection example and docs

**Files:**
- Modify: `README.md`
- Modify: `examples/fault-injection/README.md`
- Modify: `examples/fault-injection/main.go`

- [ ] **Step 1: Update README summary and feature descriptions**

In `README.md`, make these text replacements:

Replace:

```markdown
Tempest is a testing framework for deterministic Temporal workflow simulation. It currently focuses on reproducible execution, event history, invariant checks, and fault configuration/history, with deeper automatic activity fault injection on the roadmap.
```

with:

```markdown
Tempest is a testing framework for deterministic Temporal workflow simulation. It currently focuses on reproducible execution, event history, invariant checks, and explicit activity fault behavior built on Temporal's upstream test environment.
```

Replace:

```markdown
✅ **Fault scenario modeling** - configure and record injected fault scenarios, with automatic activity fault behavior evolving  
```

with:

```markdown
✅ **Fault scenario modeling** - configure explicit activity behavior and record injected fault scenarios  
```

Replace the `### 💥 Fault Injection (current + roadmap)` bullet list with:

```markdown
### 💥 Fault Injection (current + roadmap)  
- **Explicit activity behavior** - register activities with failure rates, timeout rates, static results, custom errors, and simulated latency metadata
- **Manual activity faults** - inject targeted errors for activities registered with `RegisterActivityWithBehavior`
- **Fault and activity history** - inspect injected faults and observed activity calls
- **Network simulation** - richer delay, partition, and connectivity behavior is on the roadmap
```

Replace:

```markdown
- **Activity call monitoring** - detailed invocation/result/latency tracking is planned
```

with:

```markdown
- **Activity call monitoring** - invocation/result/error/latency metadata is recorded for activities registered with behavior
```

Replace:

```markdown
- **Activity mocking** and behavior configuration
- **Retry policy compatibility** - run workflows that use Temporal retry policies; automatic timeout injection is planned
```

with:

```markdown
- **Activity mocking** and behavior configuration through upstream Temporal test APIs
- **Retry policy compatibility** - run workflows that use Temporal retry policies and explicit injected activity errors/timeouts
```

- [ ] **Step 2: Replace README Activity Behavior Configuration section**

Replace the entire section starting at `### Activity Behavior Configuration` through the closing code fence of that section with:

````markdown
### Activity Behavior Configuration

`RegisterActivityWithBehavior` is the supported fault-injection path. It registers the activity under `Name` and installs an upstream Temporal `TestWorkflowEnvironment.OnActivity` replacement. Workflows do not need code changes, but tests must opt in by registering activities through Tempest's behavior API.

```go
sim.RegisterActivityWithBehavior(ProcessPayment, simulator.ActivityBehavior{
    Name:        "ProcessPayment", // Name used by workflow.ExecuteActivity
    ReturnValue: paymentResult,    // Static successful result; omit to call the real activity
    ErrorOnly:   false,            // Set true for activities that return only error

    FailureRate: 0.1,  // Seeded chance to return an activity error
    TimeoutRate: 0.05, // Seeded chance to return a Temporal timeout error

    // Latency is recorded in ActivityCall metadata. Tempest does not sleep here;
    // activity replacements run outside workflow virtual time in the upstream SDK.
    MinLatency: 50 * time.Millisecond,
    MaxLatency: 200 * time.Millisecond,

    CustomErrors: []error{
        errors.New("insufficient funds"),
        errors.New("invalid payment method"),
    },
})

sim.InjectActivityFault("ProcessPayment", errors.New("processor unavailable"))
```
````

- [ ] **Step 3: Update README How It Works fault bullet**

Replace:

```markdown
4. **Fault configuration/history exists** - automatic activity failure, timeout, latency, and custom-error application is follow-up work
```

with:

```markdown
4. **Fault behavior is explicit** - activities registered with `RegisterActivityWithBehavior` can receive seeded failures, timeout errors, manual faults, static returns, and recorded simulated latency
```

- [ ] **Step 4: Update fault example imports**

In `examples/fault-injection/main.go`, add `errors` to the imports:

```go
import (
	"errors"
	"fmt"
	"time"

	"github.com/jmeyers35/tempest/pkg/simulator"
)
```

- [ ] **Step 5: Remove unused probabilistic `FaultConfigs` from the example**

Delete this block from `examples/fault-injection/main.go`:

```go
	// Add fault injection configurations
	config.FaultConfigs = []simulator.FaultConfig{
		{
			Type:        simulator.FaultActivityError,
			Probability: 0.05, // 5% chance of activity failures
		},
		{
			Type:        simulator.FaultNetworkDelay,
			Probability: 0.1, // 10% chance of network delays
		},
		{
			Type:        simulator.FaultActivityTimeout,
			Probability: 0.03, // 3% chance of timeouts
		},
	}
```

- [ ] **Step 6: Register example activities with behavior**

Replace the existing activity registration block:

```go
	sim.RegisterWorkflow(wf.ProcessPayment)
	sim.RegisterActivity(activities.ValidateCustomer)
	sim.RegisterActivity(activities.ReserveFunds)
	sim.RegisterActivity(activities.ProcessCharge)
	sim.RegisterActivity(activities.ReleaseReservation)
	sim.RegisterActivity(activities.SendCustomerNotification)
	sim.RegisterActivity(activities.SendMerchantNotification)
	sim.RegisterActivity(activities.UpdateMerchantAccount)
```

with:

```go
	sim.RegisterWorkflow(wf.ProcessPayment)

	// Register activities through Tempest's explicit behavior API. This uses
	// Temporal's upstream TestWorkflowEnvironment activity mock seam, so it is
	// compatible with the stock SDK and does not require fork-only internals.
	mustRegister := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	mustRegister(sim.RegisterActivityWithBehavior(activities.ValidateCustomer, simulator.ActivityBehavior{
		Name:        "ValidateCustomer",
		ReturnValue: true,
		MinLatency:  25 * time.Millisecond,
		MaxLatency:  75 * time.Millisecond,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ReserveFunds, simulator.ActivityBehavior{
		Name:        "ReserveFunds",
		ReturnValue: "reservation_12345",
		MinLatency:  50 * time.Millisecond,
		MaxLatency:  150 * time.Millisecond,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ProcessCharge, simulator.ActivityBehavior{
		Name:         "ProcessCharge",
		ReturnValue:  "charge_12345",
		MinLatency:   100 * time.Millisecond,
		MaxLatency:   250 * time.Millisecond,
		CustomErrors: []error{errors.New("payment processor unavailable")},
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ReleaseReservation, simulator.ActivityBehavior{
		Name:      "ReleaseReservation",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.SendCustomerNotification, simulator.ActivityBehavior{
		Name:      "SendCustomerNotification",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.SendMerchantNotification, simulator.ActivityBehavior{
		Name:      "SendMerchantNotification",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.UpdateMerchantAccount, simulator.ActivityBehavior{
		Name:        "UpdateMerchantAccount",
		ReturnValue: true,
	}))
```

- [ ] **Step 7: Inject a real registered activity fault**

Replace:

```go
	// Manually inject some faults for demonstration
	sim.InjectActivityFault("bank_api_call", fmt.Errorf("bank API temporarily unavailable"))
	sim.InjectNetworkDelay("database_connection", 2*time.Second)
```

with:

```go
	// Manually inject a fault for a named activity. Because ProcessCharge was
	// registered with RegisterActivityWithBehavior, the workflow will observe this
	// error when it schedules that activity.
	sim.InjectActivityFault("ProcessCharge", errors.New("bank API temporarily unavailable"))
	sim.InjectNetworkDelay("database_connection", 2*time.Second)
```

- [ ] **Step 8: Print activity call history in the example**

After:

```go
	fmt.Printf("  Events processed: %d\n", len(sim.GetEventHistory()))
	fmt.Printf("  Faults injected: %d\n", len(sim.GetFaultHistory()))
```

add:

```go
	fmt.Printf("  Activity calls observed: %d\n", len(sim.GetActivityCalls()))

	// Print activity call history
	if len(sim.GetActivityCalls()) > 0 {
		fmt.Println("\n🎬 Activity Calls:")
		for i, call := range sim.GetActivityCalls() {
			status := "success"
			if call.Error != nil {
				status = fmt.Sprintf("failed: %v", call.Error)
			}
			fmt.Printf("  %d. %s %s (simulated latency: %v)\n", i+1, call.Name, status, call.Latency)
		}
	}
```

- [ ] **Step 9: Update fault example README**

Replace the opening description in `examples/fault-injection/README.md` with:

```markdown
# Fault Injection Example

This example demonstrates Tempest's supported explicit activity fault behavior using the upstream Temporal Go SDK test environment.
```

Replace the `## What it shows` and `## Current scope` sections with:

```markdown
## What it shows

- Registering activities with `RegisterActivityWithBehavior`
- Manual activity fault injection for a named activity
- Activity call history, including arguments, errors, and simulated latency metadata
- Fault history output for debugging and reproducibility
- Integration with business invariant checks

## Current scope

Tempest does not transparently intercept Temporal SDK internals. Instead, tests opt in by registering activities through `RegisterActivityWithBehavior`, which uses Temporal's public `TestWorkflowEnvironment.OnActivity` mocking seam. This supports injected activity errors, timeout errors, static results, custom errors, and call recording while remaining compatible with upstream `go.temporal.io/sdk`.

Simulated latency is recorded in `ActivityCall.Latency`; Tempest does not sleep to emulate latency because activity replacements run outside workflow virtual time in the upstream SDK.
```

Replace the configuration examples section with:

````markdown
## Configuration examples

### Explicit activity behavior

```go
sim.RegisterActivityWithBehavior(activities.ProcessCharge, simulator.ActivityBehavior{
    Name:         "ProcessCharge",
    ReturnValue:  "charge_12345",
    FailureRate:  0.10,
    TimeoutRate:  0.05,
    MinLatency:   100 * time.Millisecond,
    MaxLatency:   250 * time.Millisecond,
    CustomErrors: []error{errors.New("payment processor unavailable")},
})
```

### Manual fault injection

```go
sim.InjectActivityFault("ProcessCharge", errors.New("bank API unavailable"))
sim.InjectNetworkDelay("database_connection", 2*time.Second)
```
````

Replace the expected output bullet list with:

```markdown
- Workflow result and payment status
- Random call and event counts
- Observed activity calls and simulated latency metadata
- Fault history for manual injected faults
- Recent simulation events
```

Replace the final key concept bullets with:

```markdown
- **Registered activities**: workflows run through Temporal's test environment using explicit Tempest behavior replacements
- **Business logic focus**: invariants check workflow-visible state
- **Roadmap**: broader network, worker-crash, and database fault modeling
```

- [ ] **Step 10: Format the example**

Run:

```bash
gofmt -w examples/fault-injection/main.go
```

Expected: command exits 0.

- [ ] **Step 11: Run all tests**

Run:

```bash
go test ./...
```

Expected: PASS.

- [ ] **Step 12: Run the updated fault-injection example**

Run:

```bash
go run examples/fault-injection/*.go
```

Expected: command exits 0 and prints activity call history plus the manual `ProcessCharge` fault.

- [ ] **Step 13: Commit docs and example updates**

Run:

```bash
git add README.md examples/fault-injection/README.md examples/fault-injection/main.go
git commit -m "docs: show explicit activity fault injection pattern"
```

Expected: commit succeeds.

---

### Task 4: Final verification

**Files:**
- No source modifications expected.

- [ ] **Step 1: Run full test suite**

Run:

```bash
go test ./...
```

Expected: PASS.

- [ ] **Step 2: Confirm upstream SDK module**

Run:

```bash
go list -m go.temporal.io/sdk
```

Expected output contains:

```text
go.temporal.io/sdk v1.44.0
```

and does not contain a local `=> ./sdk-go` replacement.

- [ ] **Step 3: Check working tree**

Run:

```bash
git status --short
```

Expected: no output.

- [ ] **Step 4: Summarize completion**

Report:

- The plan file path.
- The implementation commits.
- The verification commands and results.
- Any known limitations: explicit activity behavior only, no transparent SDK interception, simulated latency is metadata only.
