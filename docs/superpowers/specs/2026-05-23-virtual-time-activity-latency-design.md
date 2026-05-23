# Virtual-Time Activity Latency Design

## Summary

Tempest should make `ActivityBehavior.MinLatency` and `ActivityBehavior.MaxLatency` delay activity completion in Temporal test-environment virtual time. The prior implementation recorded a chosen latency in `ActivityCall.Latency`, but the workflow observed activity completion immediately. This feature changes latency from recorded metadata to workflow-visible behavior for activities registered with `RegisterActivityWithBehavior`.

The implementation should remain compatible with upstream `go.temporal.io/sdk v1.44.0` and use only public test-environment APIs:

- activity replacements created through `TestWorkflowEnvironment.OnActivity`
- `activity.ErrResultPending` for asynchronous activity completion
- `activity.GetInfo(ctx).TaskToken` to identify the pending activity
- `TestWorkflowEnvironment.RegisterDelayedCallback` to schedule completion in workflow virtual time
- `TestWorkflowEnvironment.CompleteActivity` to complete the pending activity

No Temporal SDK fork or private SDK internals are required.

## Current State

The existing explicit activity fault behavior works as follows:

1. `RegisterActivityWithBehavior` registers an activity under `ActivityBehavior.Name`.
2. Tempest defers `OnActivity` setup until `Run`.
3. The generated replacement uses `reflect.MakeFunc` to preserve the activity signature.
4. The replacement chooses a simulated latency and records it in `ActivityCall.Latency`.
5. The replacement immediately returns success, failure, timeout, or real activity fallback results.

This means latency is inspectable after the run but does not affect workflow execution, workflow timers, or activity timeouts.

## Goals

1. Make configured activity latency visible to workflow execution in Temporal virtual time.
2. Avoid wall-clock sleeps.
3. Preserve upstream Temporal SDK compatibility.
4. Let activity latency produce workflow-visible timeout behavior when it exceeds workflow activity timeouts.
5. Keep the user-facing API simple: `MinLatency` and `MaxLatency` mean virtual completion delay by default.
6. Keep `ActivityCall.Latency` as the chosen deterministic latency value.
7. Add tests that prove latency delays virtual workflow time and can trigger the workflow-visible timeout path through Tempest timeout emulation for pending mocked activities.
8. Update docs to remove the old recorded-metadata latency caveat.

## Non-Goals

- Transparent SDK-level interception of activities not registered through `RegisterActivityWithBehavior`.
- Wall-clock latency simulation with `time.Sleep`.
- Supporting virtual latency for real activity fallback in this increment.
- Simulating worker execution duration or side effects inside real activity code.
- Changing tick scheduling or invariant semantics beyond the workflow-visible effects of delayed activity completion.
- Preserving the old recorded-metadata latency semantics. The user explicitly does not require backward compatibility for that behavior.

## Proposed Behavior

### Latency semantics

For activities registered with `RegisterActivityWithBehavior`:

- If `MinLatency == 0` and `MaxLatency == 0`, the activity completes immediately as it does today.
- If latency is configured, Tempest chooses a deterministic latency with `RandomDuration(MinLatency, MaxLatency)`.
- Tempest records the chosen value in `ActivityCall.Latency`.
- Tempest returns `activity.ErrResultPending` from the replacement and schedules activity completion after the chosen latency using `RegisterDelayedCallback`.
- The workflow observes the activity as pending until the delayed callback completes it.

This changes the meaning of latency from "metadata only" to "virtual-time activity completion delay".

### Completion outcomes

The replacement should still compute the activity outcome with the existing decision order:

1. manual injected activity fault
2. `ShouldPanic`
3. `TimeoutRate`
4. `FailureRate`
5. static `ReturnValue` / `ErrorOnly`
6. real activity fallback when no modeled behavior is configured

If the chosen latency is zero, the replacement returns the computed outcome immediately.

If the chosen latency is greater than zero, the replacement schedules completion of the computed outcome and returns pending values plus `activity.ErrResultPending`.

### Strict guaranteed-outcome requirement for latency

In this increment, virtual latency should require a guaranteed modeled outcome. A behavior with positive latency must configure at least one guaranteed outcome:

- `ReturnValue`
- `ErrorOnly`
- `FailureRate >= 1`
- `TimeoutRate >= 1`

`CustomErrors` alone does not satisfy this requirement. Probabilistic `FailureRate` or `TimeoutRate` values less than `1` do not satisfy it unless paired with a static success path such as `ReturnValue` or `ErrorOnly`. `ShouldPanic` with positive latency is rejected because panic is not an asynchronous activity completion result.

Manual faults are runtime state rather than behavior registration state, so they should not be the only way to satisfy registration-time validation.

If `MinLatency` or `MaxLatency` is positive and the behavior would otherwise fall back to the real activity implementation, `RegisterActivityWithBehavior` should return a clear error such as:

```text
virtual activity latency for <name> requires modeled behavior; real activity fallback with latency is unsupported
```

This avoids misleading semantics where real activity side effects happen immediately while completion is delayed. Real activity fallback can continue to work when no latency is configured.

### Workflow-visible timeout behavior

When virtual latency exceeds a workflow's activity timeout, Tempest should emulate timeout behavior for the pending mocked activity before Tempest's delayed completion callback fires.

For example:

```go
ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
    StartToCloseTimeout: time.Minute,
})

sim.RegisterActivityWithBehavior(ProcessCharge, simulator.ActivityBehavior{
    Name:        "ProcessCharge",
    ReturnValue: "charge_123",
    MinLatency:  5 * time.Minute,
    MaxLatency:  5 * time.Minute,
})
```

The workflow should observe a workflow-visible Temporal activity timeout around virtual time `+1m` through Tempest timeout emulation for pending mocked activities, not a success at `+5m`.

The delayed callback may later attempt to complete an already-timed-out activity. That completion error should not fail the simulation; it can be ignored or recorded as debug information later. The workflow-visible timeout is the important result.

### Forced timeout behavior

`TimeoutRate` remains useful and should continue to mean a forced timeout-like activity result independent of workflow timeout settings. It is distinct from the workflow-visible timeout path caused by latency exceeding activity timeout and Tempest timeout emulation for pending mocked activities.

Docs should explain:

- use latency greater than activity timeout to exercise the workflow-visible timeout path through Tempest timeout emulation for pending mocked activities,
- use `TimeoutRate` to force timeout errors without relying on activity options.

## Implementation Sketch

### Pending return helper

Add a helper that returns zero values for all non-error return positions and `activity.ErrResultPending` as the final error:

```go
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

### Delayed completion helper

Add a helper that extracts the activity context from the first reflected argument, obtains the task token, schedules completion, and returns pending values:

```go
func (s *Simulator) delayedActivityCompletion(activityType reflect.Type, args []reflect.Value, returns []reflect.Value, latency time.Duration) []reflect.Value {
    ctx := args[0].Interface().(context.Context)
    taskToken := sdkactivity.GetInfo(ctx).TaskToken
    result := activityResult(returns)
    err := returnedError(returns)

    s.testenv.RegisterDelayedCallback(func() {
        _ = s.testenv.CompleteActivity(taskToken, result, err)
    }, latency)

    return pendingActivityReturns(activityType)
}
```

The existing signature validation already requires a context-like first argument, but delayed completion specifically needs `context.Context` because Temporal activities use `context.Context`. If any existing helper permits workflow context for activities, this feature should reject virtual latency for non-`context.Context` activity signatures.

### Replacement flow

Update the generated replacement roughly as follows:

```go
replacement := reflect.MakeFunc(activityType, func(args []reflect.Value) []reflect.Value {
    call := ActivityCall{...}
    defer func() { s.recordActivityCall(call) }()

    returns := s.activityBehaviorReturns(activityName, behavior, activity, args, &call)
    if call.Latency > 0 {
        return s.delayedActivityCompletion(activityType, args, returns, call.Latency)
    }
    return returns
})
```

`ShouldPanic` should still panic immediately. Panic is not an asynchronous activity completion result.

### Validation

Add a registration-time validation helper:

```go
func behaviorHasGuaranteedModeledOutcome(behavior ActivityBehavior) bool {
    return behavior.ReturnValue != nil ||
        behavior.ErrorOnly ||
        behavior.FailureRate >= 1 ||
        behavior.TimeoutRate >= 1
}
```

If `simulatedActivityLatency` could choose a positive latency, reject panic behavior and require a guaranteed modeled outcome:

```go
func behaviorCanDelay(behavior ActivityBehavior) bool {
    return behavior.MinLatency > 0 || behavior.MaxLatency > 0
}
```

If `behaviorCanDelay(behavior) && behavior.ShouldPanic`, return a clear unsupported panic error from `RegisterActivityWithBehavior`.

If `behaviorCanDelay(behavior) && !behaviorHasGuaranteedModeledOutcome(behavior)`, return the clear error from `RegisterActivityWithBehavior`.

Also validate latency bounds consistently:

- negative latency values should be rejected,
- `MinLatency > MaxLatency` should be rejected.

The existing `RandomDuration` handles `min >= max` by returning min, but registration should reject invalid ranges for clarity.

## Testing Strategy

Add tests before implementation.

### 1. Latency advances workflow virtual time

Create a workflow that executes `BehaviorActivity` with a generous activity timeout. Register behavior:

```go
ActivityBehavior{
    Name:        "BehaviorActivity",
    ReturnValue: "approved",
    MinLatency:  5 * time.Minute,
    MaxLatency:  5 * time.Minute,
}
```

Assert:

- `Run` succeeds,
- `sim.testenv.Now().UTC()` is at least start time plus 5 minutes,
- `GetActivityCalls()[0].Latency == 5*time.Minute`.

### 2. Latency shorter than timeout succeeds

Use an activity timeout of 10 minutes and latency of 5 minutes. Assert workflow succeeds and returns the expected value.

This can be combined with the first test if the workflow exposes the result.

### 3. Latency longer than timeout fails with workflow-visible timeout

Create a workflow variant with `StartToCloseTimeout: time.Minute` and no retry policy or `MaximumAttempts: 1`. Register behavior with static success and 5-minute latency. Assert:

- `Run` returns an error,
- the error is or contains a Temporal timeout error,
- the recorded call latency is 5 minutes.

### 4. Positive latency without a guaranteed modeled outcome is rejected

Register behavior with only `Name`, `MinLatency`, and `MaxLatency`, and a real activity fallback. Assert `RegisterActivityWithBehavior` returns the clear unsupported-real-fallback error.

### 5. Negative and inverted latency ranges are rejected

Add tests for:

- `MinLatency < 0`,
- `MaxLatency < 0`,
- `MinLatency > MaxLatency`.

### 6. Existing behavior tests still pass

Existing failure/manual fault/forced timeout/static return/panic tests should continue to pass.

Final verification:

```bash
go test ./...
```

## Documentation Updates

Update README's Activity Behavior Configuration section:

- Replace the old recorded-metadata latency caveat with virtual-time latency semantics.
- Explain that Tempest uses Temporal test-environment virtual time, not wall-clock sleep.
- Explain that latency can be used to exercise workflow-visible activity timeout behavior through Tempest timeout emulation for pending mocked activities.
- Explain that virtual latency currently requires a guaranteed modeled outcome and does not support real activity fallback.

Update `examples/fault-injection/README.md` similarly.

Optionally update `examples/fault-injection/main.go` output language from "simulated latency" to "virtual latency" if that improves clarity.

## Rollout Plan

1. Commit this design spec.
2. After user approval, write an implementation plan in `docs/superpowers/plans/`.
3. Implement with TDD:
   - red tests for virtual latency success and timeout,
   - registration validation tests,
   - minimal implementation,
   - docs updates.
4. Run `go test ./...`.
5. Run the fault-injection example if changed.
6. Commit implementation and docs.

## Risks and Mitigations

### Risk: Async completion return construction is wrong

The replacement must return exactly the activity signature's return types. Mitigation: add helper tests for activities returning `(string, error)` and `error`-only activities if needed.

### Risk: Completing after timeout returns an error

If latency exceeds the activity timeout, the delayed callback may later try to complete a timed-out activity. Mitigation: ignore the completion error for now; the workflow-visible timeout is expected behavior.

### Risk: Real activity fallback semantics are misleading

Real activity code would execute immediately while completion is delayed. Mitigation: reject positive latency without a guaranteed modeled outcome in this increment.

### Risk: `TimeoutRate` and workflow-visible timeout semantics confuse users

Mitigation: docs should distinguish forced timeout injection from the workflow-visible timeout path caused by latency exceeding activity timeout and Tempest timeout emulation for pending mocked activities.

### Risk: Workflow virtual time does not advance as expected

Temporal's test environment time-skips when workflows are blocked. Mitigation: tests should assert `testenv.Now()` and workflow outcomes after delayed completion.
