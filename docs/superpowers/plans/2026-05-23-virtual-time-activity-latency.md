# Virtual-Time Activity Latency Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use /skill:subagent-driven-development (recommended) or /skill:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make `ActivityBehavior.MinLatency` and `ActivityBehavior.MaxLatency` delay activity completion in Temporal test-environment virtual time instead of only recording latency metadata.

**Architecture:** Behavior activity replacements will keep computing a deterministic outcome with the existing decision order. When the chosen latency is positive, the replacement will return `activity.ErrResultPending`, schedule `TestWorkflowEnvironment.CompleteActivity` with `RegisterDelayedCallback`, and let Temporal virtual time control when the workflow observes activity completion. Positive latency will require a guaranteed modeled outcome in this increment so real activity side effects are not misleadingly executed before delayed completion.

**Tech Stack:** Go, Temporal Go SDK `testsuite.TestWorkflowEnvironment`, `go.temporal.io/sdk/activity`, `activity.ErrResultPending`, `activity.GetInfo`, `RegisterDelayedCallback`, `CompleteActivity`, `testify/require`.

---

## File Structure

- Modify: `pkg/simulator/simulator.go`
  - Validate latency bounds during behavior registration.
  - Reject positive latency without a guaranteed modeled outcome.
  - Add helpers for virtual-time async activity completion.
  - Return pending activity results when latency is positive.
- Modify: `pkg/simulator/simulator_test.go`
  - Add workflow fixtures for activity latency success and the workflow-visible timeout path.
  - Add red tests for virtual latency advancing workflow time, timeout emulation for pending mocked activities, unsupported real fallback latency, and invalid latency ranges.
- Modify: `README.md`
  - Replace the old recorded-metadata latency caveat with virtual-time latency semantics.
  - Explain no wall-clock sleep, workflow-visible timeout behavior via Tempest timeout emulation for pending mocked activities, and guaranteed-outcome requirement.
- Modify: `examples/fault-injection/README.md`
  - Replace the old recorded-metadata caveat with virtual-time latency behavior.
- Modify: `examples/fault-injection/main.go`
  - Rename output text from “simulated latency” to “virtual latency”.

---

### Task 1: Add failing virtual latency tests

**Files:**
- Modify: `pkg/simulator/simulator_test.go`

- [ ] **Step 1: Add latency workflow fixtures**

Add these fixtures after `behaviorActivityWorkflow` and before `behaviorActivity`:

```go
func latencyActivityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Minute,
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

func shortTimeoutActivityWorkflow(ctx workflow.Context, input string) (string, error) {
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
```

- [ ] **Step 2: Add virtual latency success test**

Add this test after `TestRegisterActivityWithBehaviorReturnsStaticValueAndRecordsLatency`:

```go
func TestRegisterActivityWithBehaviorLatencyAdvancesVirtualTime(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 20
	config.TickIncrement = time.Minute

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(latencyActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  5 * time.Minute,
		MaxLatency:  5 * time.Minute,
	})
	require.NoError(t, err)

	err = sim.Run(latencyActivityWorkflow, "payment-1")
	require.NoError(t, err)
	require.GreaterOrEqual(t, sim.testenv.Now().UTC(), sim.startTime.Add(5*time.Minute))

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 5*time.Minute, calls[0].Latency)
	require.Equal(t, "approved", calls[0].Result)
	require.NoError(t, calls[0].Error)
}
```

- [ ] **Step 3: Add workflow-visible timeout test**

Add this timeout-emulation test after the virtual latency success test:

```go
func TestRegisterActivityWithBehaviorLatencyLongerThanActivityTimeoutFailsWithTimeoutEmulation(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 20
	config.TickIncrement = time.Minute

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(shortTimeoutActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  5 * time.Minute,
		MaxLatency:  5 * time.Minute,
	})
	require.NoError(t, err)

	err = sim.Run(shortTimeoutActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "timeout")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 5*time.Minute, calls[0].Latency)
}
```

- [ ] **Step 4: Add positive latency real fallback rejection test**

Add this test after the workflow-visible timeout test:

```go
func TestRegisterActivityWithBehaviorRejectsLatencyWithoutModeledOutcome(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:       "BehaviorActivity",
		MinLatency: time.Minute,
		MaxLatency: time.Minute,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "virtual activity latency for BehaviorActivity requires modeled behavior")
}
```

- [ ] **Step 5: Add invalid latency range tests**

Add this test after the real fallback rejection test:

```go
func TestRegisterActivityWithBehaviorRejectsInvalidLatencyRanges(t *testing.T) {
	tests := []struct {
		name     string
		behavior ActivityBehavior
		wantErr  string
	}{
		{
			name: "negative min latency",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  -time.Second,
			},
			wantErr: "activity latency must be non-negative",
		},
		{
			name: "negative max latency",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MaxLatency:  -time.Second,
			},
			wantErr: "activity latency must be non-negative",
		},
		{
			name: "min greater than max",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  2 * time.Minute,
				MaxLatency:  time.Minute,
			},
			wantErr: "minimum activity latency",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := DefaultConfig()
			config.Seed = 123

			sim, err := NewWithConfig(config)
			require.NoError(t, err)

			err = sim.RegisterActivityWithBehavior(behaviorActivity, tt.behavior)
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
```

- [ ] **Step 6: Format tests**

Run:

```bash
gofmt -w pkg/simulator/simulator_test.go
```

Expected: command exits 0.

- [ ] **Step 7: Verify the new tests fail before implementation**

Run:

```bash
go test ./pkg/simulator -run 'TestRegisterActivityWithBehavior(Latency|Rejects)'
```

Expected: FAIL. The virtual latency success test should fail because time does not advance by latency, and validation tests should fail because latency validation is not implemented yet.

---

### Task 2: Implement virtual-time latency

**Files:**
- Modify: `pkg/simulator/simulator.go`

- [ ] **Step 1: Add `context` import**

Update the import block in `pkg/simulator/simulator.go` to include `context` and keep existing imports:

```go
import (
	"context"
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

- [ ] **Step 2: Add behavior latency validation to `RegisterActivityWithBehavior`**

In `RegisterActivityWithBehavior`, after `validateActivitySignature` and before `validateActivityReturns`, add:

```go
	if err := validateActivityBehaviorLatency(behavior); err != nil {
		return err
	}
```

The function should look like:

```go
func (s *Simulator) RegisterActivityWithBehavior(activity any, behavior ActivityBehavior) error {
	// The behavior.Name should match what the workflow calls (e.g., "ValidateCustomer")
	if behavior.Name == "" {
		return fmt.Errorf("behavior.Name must be set to match the string used in workflow.ExecuteActivity()")
	}

	// Validate activity function signature
	if err := s.validateActivitySignature(activity); err != nil {
		return fmt.Errorf("invalid activity signature for %s: %w", behavior.Name, err)
	}

	if err := validateActivityBehaviorLatency(behavior); err != nil {
		return err
	}

	activityType := reflect.TypeOf(activity)
```

- [ ] **Step 3: Add latency validation helpers**

Add these helpers after `validateActivitySignature`:

```go
func validateActivityBehaviorLatency(behavior ActivityBehavior) error {
	if behavior.MinLatency < 0 || behavior.MaxLatency < 0 {
		return fmt.Errorf("activity latency must be non-negative")
	}

	if behavior.MaxLatency > 0 && behavior.MinLatency > behavior.MaxLatency {
		return fmt.Errorf("minimum activity latency (%v) cannot be greater than maximum activity latency (%v)", behavior.MinLatency, behavior.MaxLatency)
	}

	if behaviorHasPositiveLatency(behavior) && behavior.ShouldPanic {
		return fmt.Errorf("virtual activity latency for %s does not support ShouldPanic", behavior.Name)
	}

	if behaviorHasPositiveLatency(behavior) && !behaviorHasGuaranteedModeledOutcome(behavior) {
		return fmt.Errorf("virtual activity latency for %s requires modeled behavior; real activity fallback with latency is unsupported", behavior.Name)
	}

	return nil
}

func behaviorHasPositiveLatency(behavior ActivityBehavior) bool {
	return behavior.MinLatency > 0 || behavior.MaxLatency > 0
}

func behaviorHasGuaranteedModeledOutcome(behavior ActivityBehavior) bool {
	return behavior.ReturnValue != nil ||
		behavior.ErrorOnly ||
		behavior.FailureRate >= 1 ||
		behavior.TimeoutRate >= 1
}
```

- [ ] **Step 4: Update replacement flow to delay completion when latency is positive**

In `setupDynamicActivityMock`, replace the replacement body:

```go
	replacement := reflect.MakeFunc(activityType, func(args []reflect.Value) []reflect.Value {
		call := ActivityCall{
			Name:      activityName,
			Args:      activityArgs(args),
			Timestamp: s.testenv.Now().UTC(),
			Latency:   s.simulatedActivityLatency(behavior),
		}
		defer func() {
			s.recordActivityCall(call)
		}()

		return s.activityBehaviorReturns(activityName, behavior, activity, args, &call)
	})
```

with:

```go
	replacement := reflect.MakeFunc(activityType, func(args []reflect.Value) []reflect.Value {
		call := ActivityCall{
			Name:      activityName,
			Args:      activityArgs(args),
			Timestamp: s.testenv.Now().UTC(),
			Latency:   s.simulatedActivityLatency(behavior),
		}
		defer func() {
			s.recordActivityCall(call)
		}()

		returns := s.activityBehaviorReturns(activityName, behavior, activity, args, &call)
		if call.Latency > 0 {
			return s.delayedActivityCompletion(activityType, args, returns, call.Latency)
		}
		return returns
	})
```

- [ ] **Step 5: Add delayed completion helpers**

Add these helpers after `simulatedActivityLatency`:

```go
func (s *Simulator) delayedActivityCompletion(activityType reflect.Type, args []reflect.Value, returns []reflect.Value, latency time.Duration) []reflect.Value {
	ctx, ok := args[0].Interface().(context.Context)
	if !ok {
		panic(fmt.Sprintf("virtual activity latency requires context.Context as first argument, got %s", args[0].Type()))
	}

	taskToken := sdkactivity.GetInfo(ctx).TaskToken
	result := activityResult(returns)
	err := returnedError(returns)

	s.testenv.RegisterDelayedCallback(func() {
		_ = s.testenv.CompleteActivity(taskToken, result, err)
	}, latency)

	return pendingActivityReturns(activityType)
}

func pendingActivityReturns(activityType reflect.Type) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = reflect.Zero(activityType.Out(i))
	}
	returns[numOut-1] = reflect.ValueOf(sdkactivity.ErrResultPending)
	return returns
}
```

- [ ] **Step 6: Format simulator implementation**

Run:

```bash
gofmt -w pkg/simulator/simulator.go
```

Expected: command exits 0.

- [ ] **Step 7: Verify targeted tests pass**

Run:

```bash
go test ./pkg/simulator -run 'TestRegisterActivityWithBehavior(Latency|Rejects)'
```

Expected: PASS.

- [ ] **Step 8: Verify existing behavior tests still pass**

Run:

```bash
go test ./pkg/simulator -run 'TestRegisterActivity(WithBehavior|Behavior)'
```

Expected: PASS.

- [ ] **Step 9: Commit implementation and tests**

Run:

```bash
git add pkg/simulator/simulator.go pkg/simulator/simulator_test.go
git commit -m "feat: simulate activity latency with virtual time"
```

Expected: commit succeeds.

---

### Task 3: Update latency documentation and example wording

**Files:**
- Modify: `README.md`
- Modify: `examples/fault-injection/README.md`
- Modify: `examples/fault-injection/main.go`

- [ ] **Step 1: Update README Activity Behavior Configuration latency caveat**

In `README.md`, replace:

```markdown
    // Latency is recorded in ActivityCall metadata. Tempest does not sleep here;
    // activity replacements run outside workflow virtual time in the upstream SDK.
    MinLatency: 50 * time.Millisecond,
    MaxLatency: 200 * time.Millisecond,
```

with:

```markdown
    // Latency delays activity completion in Temporal test virtual time.
    // Tempest does not use wall-clock sleep. Configure latency greater than
    // the workflow's activity timeout to exercise the workflow-visible timeout
    // path through Tempest timeout emulation for pending mocked activities.
    MinLatency: 50 * time.Millisecond,
    MaxLatency: 200 * time.Millisecond,
```

- [ ] **Step 2: Add README guaranteed outcome note**

After the Activity Behavior Configuration code block, add this paragraph:

```markdown
Positive latency currently requires a guaranteed modeled outcome: `ReturnValue`, `ErrorOnly`, `FailureRate >= 1`, or `TimeoutRate >= 1`. `CustomErrors` alone and probabilistic failure or timeout rates less than `1` are not sufficient unless paired with `ReturnValue` or `ErrorOnly`. `ShouldPanic` with positive latency is rejected because panic is not an asynchronous activity completion result. Real activity fallback with virtual latency is intentionally rejected so activity side effects are not executed immediately while completion is delayed.
```

- [ ] **Step 3: Update README How It Works fault bullet**

In `README.md`, replace:

```markdown
4. **Fault behavior is explicit** - activities registered with `RegisterActivityWithBehavior` can receive seeded failures, timeout errors, manual faults, static returns, and recorded simulated latency
```

with:

```markdown
4. **Fault behavior is explicit** - activities registered with `RegisterActivityWithBehavior` can receive seeded failures, timeout errors, manual faults, static returns, and virtual-time latency
```

- [ ] **Step 4: Update fault-injection README current scope latency caveat**

In `examples/fault-injection/README.md`, replace:

```markdown
Simulated latency is recorded in `ActivityCall.Latency`; Tempest does not sleep to emulate latency because activity replacements run outside workflow virtual time in the upstream SDK.
```

with:

```markdown
Simulated latency delays activity completion in Temporal test virtual time and is also recorded in `ActivityCall.Latency`. Tempest does not use wall-clock sleep. Positive latency currently requires a guaranteed modeled outcome: a static return, error-only behavior, guaranteed failure, or guaranteed forced timeout. Custom errors only customize guaranteed failures; they do not satisfy the requirement by themselves. Panics with positive latency are rejected.
```

- [ ] **Step 5: Update fault-injection example output text**

In `examples/fault-injection/main.go`, replace:

```go
			fmt.Printf("  %d. %s %s (simulated latency: %v)\n", i+1, call.Name, status, call.Latency)
```

with:

```go
			fmt.Printf("  %d. %s %s (virtual latency: %v)\n", i+1, call.Name, status, call.Latency)
```

- [ ] **Step 6: Format example**

Run:

```bash
gofmt -w examples/fault-injection/main.go
```

Expected: command exits 0.

- [ ] **Step 7: Run all tests**

Run:

```bash
go test ./...
```

Expected: PASS.

- [ ] **Step 8: Run fault-injection example**

Run:

```bash
go run examples/fault-injection/*.go
```

Expected: exits 0 and prints activity call history with “virtual latency”.

- [ ] **Step 9: Commit docs and example updates**

Run:

```bash
git add README.md examples/fault-injection/README.md examples/fault-injection/main.go
git commit -m "docs: describe virtual-time activity latency"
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

- [ ] **Step 2: Run fault-injection example**

Run:

```bash
go run examples/fault-injection/*.go
```

Expected: exits 0.

- [ ] **Step 3: Confirm upstream SDK module**

Run:

```bash
go list -m go.temporal.io/sdk
```

Expected output contains:

```text
go.temporal.io/sdk v1.44.0
```

and does not contain a local `=> ./sdk-go` replacement.

- [ ] **Step 4: Check working tree**

Run:

```bash
git status --short
```

Expected: no output.

- [ ] **Step 5: Summarize completion**

Report:

- The spec and plan file paths.
- The implementation commits.
- The verification commands and results.
- Known limitation: positive virtual latency requires a guaranteed modeled outcome; real activity fallback with latency is intentionally rejected.
