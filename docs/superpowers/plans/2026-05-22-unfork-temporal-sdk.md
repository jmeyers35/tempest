# Unfork Temporal SDK Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use /skill:subagent-driven-development (recommended) or /skill:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Prove Tempest can build and run against the latest upstream Temporal Go SDK without the local `sdk-go` fork.

**Architecture:** Replace fork-only manual time controls with upstream `TestWorkflowEnvironment.RegisterDelayedCallback` ticks. Keep the existing `Simulator.Run(wf, args...)` API, but let Temporal's test environment own time progression and have Tempest observe deterministic tick callbacks for invariant/fault processing.

**Tech Stack:** Go 1.24, latest upstream `go.temporal.io/sdk`, `go.temporal.io/sdk/testsuite`, `github.com/stretchr/testify`.

---

## File structure

- Modify `go.mod`: remove `replace go.temporal.io/sdk => ./sdk-go` and upgrade `go.temporal.io/sdk` to latest upstream.
- Modify `go.sum`: refresh after `go mod tidy`.
- Modify `pkg/simulator/simulator.go`: remove fork-only calls, add deterministic start time, schedule tick callbacks, propagate workflow errors.
- Create `pkg/simulator/simulator_test.go`: add focused tests for upstream time progression, invariant callback failure, workflow error propagation, and module resolution.
- Optionally modify `.gitmodules`: only if implementation chooses to remove the submodule in this spike. The design allows leaving `sdk-go/` as unused follow-up cleanup, so do not remove `.gitmodules` unless explicitly necessary.

---

### Task 1: Add characterization tests for the unfork spike

**Files:**
- Create: `pkg/simulator/simulator_test.go`

- [ ] **Step 1: Write failing tests**

Create `pkg/simulator/simulator_test.go` with this content:

```go
package simulator

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"
)

func sleepingWorkflow(ctx workflow.Context) error {
	return workflow.Sleep(ctx, time.Hour)
}

func failingWorkflow(ctx workflow.Context) error {
	return errors.New("workflow failed intentionally")
}

func TestRunCompletesWorkflowThatSleepsUsingUpstreamTimeSkipping(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)

	err = sim.Run(sleepingWorkflow)
	require.NoError(t, err)
	require.NotEmpty(t, sim.GetEventHistory())
}

func TestRunReturnsInvariantFailureFromScheduledTick(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)
	sim.RegisterInvariant(sleepingWorkflow, Invariant{
		Name: "deliberate invariant failure",
		Check: func() bool {
			return false
		},
	})

	err = sim.Run(sleepingWorkflow)
	require.Error(t, err)

	var invariantErr *InvariantFailureError
	require.ErrorAs(t, err, &invariantErr)
	require.Equal(t, "deliberate invariant failure", invariantErr.InvariantName)
}

func TestRunReturnsWorkflowError(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 10

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(failingWorkflow)

	err = sim.Run(failingWorkflow)
	require.Error(t, err)
	require.Contains(t, err.Error(), "workflow failed intentionally")
}

func TestTemporalSDKResolvesToUpstreamModule(t *testing.T) {
	cmd := exec.Command("go", "list", "-m", "go.temporal.io/sdk")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))

	resolved := strings.TrimSpace(string(output))
	require.Contains(t, resolved, "go.temporal.io/sdk v")
	require.NotContains(t, resolved, "=> ./sdk-go")
}
```

- [ ] **Step 2: Run tests and verify expected failures on current code**

Run:

```bash
go test ./pkg/simulator
```

Expected before implementation:

- `TestRunReturnsWorkflowError` fails because `Run` currently returns `nil` for failed workflows.
- `TestTemporalSDKResolvesToUpstreamModule` fails because `go.mod` still contains `replace go.temporal.io/sdk => ./sdk-go`.

- [ ] **Step 3: Commit tests**

Run:

```bash
git add pkg/simulator/simulator_test.go
git commit -m "test: characterize upstream sdk unfork behavior"
```

---

### Task 2: Upgrade to latest upstream Temporal Go SDK and remove fork-only calls

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`
- Modify: `pkg/simulator/simulator.go`

- [ ] **Step 1: Remove local SDK replacement and upgrade dependency**

Run:

```bash
go mod edit -dropreplace go.temporal.io/sdk
```

Run:

```bash
go get go.temporal.io/sdk@latest
```

Run:

```bash
go mod tidy
```

- [ ] **Step 2: Confirm compile failure identifies fork-only methods**

Run:

```bash
go test ./pkg/simulator
```

Expected at this point:

```text
sim.testenv.SetAutoSkipTime undefined
sim.testenv.AdvanceTime undefined
```

The exact line numbers may differ. Do not reintroduce the replace directive.

- [ ] **Step 3: Add deterministic start-time state to `Simulator`**

In `pkg/simulator/simulator.go`, extend the `Simulator` struct by adding fields after `currentTime time.Time`:

```go
	startTime     time.Time
	ticks         int
	runErr        error
```

In `NewWithConfig`, replace the current `currentTime` initialization:

```go
		currentTime:       time.Now(), // Start time for simulation
```

with:

```go
		startTime:         time.Unix(0, 0).UTC(),
		currentTime:       time.Unix(0, 0).UTC(),
```

- [ ] **Step 4: Remove fork-only setup from `NewWithConfig`**

In `NewWithConfig`, delete these lines:

```go
	// We want fine grained control of time advancement
	sim.testenv.SetAutoSkipTime(false)
```

Keep the existing `SetTestTimeout(1 * time.Hour)` line.

Immediately after `sim.testenv = sim.wfTestSuite.NewTestWorkflowEnvironment()`, add:

```go
	sim.testenv.SetStartTime(sim.startTime)
```

- [ ] **Step 5: Replace `Run`, `scheduleTickEvents`, and `tick` with upstream callback scheduling**

In `pkg/simulator/simulator.go`, replace the entire current `Run`, `scheduleTickEvents`, and `tick` methods with this implementation:

```go
// Run executes the workflow and schedules deterministic simulator ticks through
// Temporal's upstream test environment callbacks.
func (s *Simulator) Run(wf any, input ...any) error {
	if err := s.validateWorkflowInputs(wf, input); err != nil {
		return fmt.Errorf("workflow validation failed: %w", err)
	}

	s.ticks = 0
	s.runErr = nil
	s.eventQueue = NewEventQueue()
	s.eventHistory = s.eventHistory[:0]
	s.currentTime = s.startTime
	s.wfStarted = make(chan struct{})
	s.wfCompleted = make(chan struct{})

	s.scheduleTickCallbacks(wf)

	s.recordEvent(EventWorkflowStart, s.startTime, "Workflow execution started")
	s.testenv.ExecuteWorkflow(wf, input...)
	close(s.wfStarted)
	close(s.wfCompleted)

	if s.runErr != nil {
		return s.runErr
	}

	if workflowErr := s.testenv.GetWorkflowError(); workflowErr != nil {
		return workflowErr
	}

	return nil
}

func (s *Simulator) scheduleTickCallbacks(wf any) {
	maxTicks := s.config.MaxTicks
	if maxTicks <= 0 {
		maxTicks = MAX_TICKS
	}

	for tick := 1; tick <= maxTicks; tick++ {
		tick := tick
		delay := time.Duration(tick) * s.tickIncrement
		s.testenv.RegisterDelayedCallback(func() {
			if s.runErr != nil {
				return
			}

			s.ticks = tick
			s.currentTime = s.startTime.Add(delay)
			s.recordEvent(EventTick, s.currentTime, fmt.Sprintf("Tick %d processed at %v", tick, s.currentTime))
			s.faultInjector.ProcessFaultInjection()

			if err := s.checkInvariants(wf); err != nil {
				s.runErr = fmt.Errorf("invariant check failed during tick: %w", err)
			}
		}, delay)
	}
}

func (s *Simulator) recordEvent(eventType EventType, timestamp time.Time, details string) {
	s.eventHistory = append(s.eventHistory, EventRecord{
		Tick:      len(s.eventHistory),
		Timestamp: timestamp,
		Type:      eventType,
		Details:   details,
	})
}
```

- [ ] **Step 6: Keep legacy event helpers compiling but no longer fork-dependent**

Leave `scheduleEvent` and `processEvent` in place for now so the spike stays small. Replace the old `tick` method body if it still exists:

```go
func (s *Simulator) tick() {
	// Upstream Temporal Go SDK owns test time progression. Ticks are scheduled
	// through RegisterDelayedCallback in scheduleTickCallbacks.
}
```

If `tick` was removed by Step 5, do not add it back unless another method still references it.

- [ ] **Step 7: Run package tests**

Run:

```bash
go test ./pkg/simulator
```

Expected: all `pkg/simulator` tests pass.

- [ ] **Step 8: Commit upstream SDK migration**

Run:

```bash
git add go.mod go.sum pkg/simulator/simulator.go
git commit -m "feat: run simulator on upstream Temporal SDK"
```

---

### Task 3: Verify examples and adjust only for upstream-compatible semantics

**Files:**
- Modify only if needed: `examples/basic/main.go`
- Modify only if needed: `examples/payment-processing/main.go`
- Modify only if needed: `examples/fault-injection/main.go`
- Modify only if needed: `examples/race-condition/main.go`
- Modify only if needed: `pkg/simulator/simulator.go`

- [ ] **Step 1: Run focused project verification**

Run:

```bash
go test ./pkg/... ./examples/basic ./examples/payment-processing ./examples/fault-injection ./examples/race-condition
```

Expected: all compile and test successfully.

- [ ] **Step 2: Run examples**

Run:

```bash
go run examples/basic/*.go
```

Expected: the basic example returns an invariant error because balance becomes negative.

Run:

```bash
go run examples/payment-processing/*.go
```

Expected: payment example completes or reports a workflow-level error. Do not attempt to make activity fault behavior work in this task.

Run:

```bash
go run examples/fault-injection/*.go
```

Expected: fault records may still be informational only. Do not implement full fault injection in this task.

Run:

```bash
go run examples/race-condition/*.go
```

Expected: race-condition example reports an invariant failure from oversold inventory.

- [ ] **Step 3: If examples reveal tick callbacks after workflow completion causing spurious failures, guard invariant checks**

Only if an example fails because a scheduled callback runs after workflow completion and checks invariants too late, update the callback in `scheduleTickCallbacks` to skip once the Temporal environment reports completion:

```go
		s.testenv.RegisterDelayedCallback(func() {
			if s.runErr != nil || s.testenv.IsWorkflowCompleted() {
				return
			}

			s.ticks = tick
			s.currentTime = s.startTime.Add(delay)
			s.recordEvent(EventTick, s.currentTime, fmt.Sprintf("Tick %d processed at %v", tick, s.currentTime))
			s.faultInjector.ProcessFaultInjection()

			if err := s.checkInvariants(wf); err != nil {
				s.runErr = fmt.Errorf("invariant check failed during tick: %w", err)
			}
		}, delay)
```

After changing it, rerun:

```bash
go test ./pkg/simulator
```

Expected: all simulator tests still pass.

- [ ] **Step 4: Commit example compatibility fixes if any files changed**

If no files changed, skip this commit.

If files changed, run:

```bash
git add pkg/simulator/simulator.go examples/basic/main.go examples/payment-processing/main.go examples/fault-injection/main.go examples/race-condition/main.go
git commit -m "fix: preserve examples on upstream Temporal SDK"
```

---

### Task 4: Final cleanup and verification

**Files:**
- Modify: `go.mod` only if stale dependencies remain after tidy.
- Modify: `go.sum` only if stale checksums remain after tidy.

- [ ] **Step 1: Confirm no active dependency on the local SDK fork**

Run:

```bash
go list -m go.temporal.io/sdk
```

Expected output shape:

```text
go.temporal.io/sdk v1.x.y
```

The output must not include:

```text
=> ./sdk-go
```

Run:

```bash
grep -R "SetAutoSkipTime\|AdvanceTime" -n pkg examples go.mod
```

Expected: no matches.

Run:

```bash
grep -R "replace go.temporal.io/sdk" -n go.mod
```

Expected: no matches.

- [ ] **Step 2: Run full relevant verification**

Run:

```bash
go test ./pkg/... ./examples/basic ./examples/payment-processing ./examples/fault-injection ./examples/race-condition
```

Expected: all pass.

Run:

```bash
go run examples/basic/*.go
```

Expected: exits successfully as a process, while printing the expected invariant error.

Run:

```bash
go run examples/race-condition/*.go
```

Expected: exits successfully as a process, while printing the expected invariant error.

- [ ] **Step 3: Review final diff**

Run:

```bash
git diff --stat HEAD~3..HEAD
```

Expected: changes are limited to simulator tests, simulator implementation, and module files, plus any narrowly required example compatibility edits.

Run:

```bash
git status --short
```

Expected: clean working tree.

- [ ] **Step 4: Commit final tidy if needed**

If `go mod tidy` or verification changed `go.mod` or `go.sum`, run:

```bash
git add go.mod go.sum
git commit -m "chore: tidy upstream Temporal SDK dependencies"
```

If there are no changes, do not create an empty commit.

---

## Plan self-review

- Spec coverage: dependency removal, upstream SDK upgrade, fork-only API removal, callback-based ticks, workflow error propagation, and verification are covered by Tasks 1-4.
- Placeholder scan: no placeholders remain; all code snippets and commands are concrete.
- Type consistency: tests use existing exported simulator APIs; implementation snippets use existing `EventType`, `EventRecord`, `InvariantFailureError`, `FaultInjector`, and `TestWorkflowEnvironment` APIs.
