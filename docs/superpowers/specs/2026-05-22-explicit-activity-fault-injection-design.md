# Explicit Activity Fault Injection Design

> **Current status:** The latency portions of this historical design were superseded by `docs/superpowers/specs/2026-05-23-virtual-time-activity-latency-design.md` and `docs/superpowers/plans/2026-05-23-virtual-time-activity-latency.md`. `ActivityBehavior.MinLatency` and `ActivityBehavior.MaxLatency` now delay activity completion in Temporal test virtual time for supported modeled behavior.

## Summary

Tempest should support practical activity fault injection while remaining compatible with upstream `go.temporal.io/sdk v1.44.0`. The supported design is explicit opt-in activity behavior registration through `RegisterActivityWithBehavior`, implemented using Temporal's public `TestWorkflowEnvironment.OnActivity` mock replacement API. Tempest will not claim transparent SDK-level interception of all activity execution.

## Current State

Tempest currently provides these public fault-related types and methods:

- `simulator.ActivityBehavior`
- `simulator.ActivityCall`
- `simulator.FaultConfig`
- `simulator.Invariant`
- `Simulator.RegisterActivityWithBehavior`
- `Simulator.InjectActivityFault`
- `Simulator.GetActivityCalls`
- `Simulator.GetFaultHistory`

The current implementation has important limitations:

- `RegisterActivityWithBehavior` installs static Temporal activity mock returns.
- `ActivityBehavior.ReturnValue` and `ActivityBehavior.ErrorOnly` affect the mock result.
- `ActivityBehavior.FailureRate`, `TimeoutRate`, `MinLatency`, `MaxLatency`, `CustomErrors`, and `ShouldPanic` are metadata only and are not applied to activity execution.
- `InjectActivityFault` records a fault, but registered activities do not consult the fault injector.
- `GetActivityCalls` returns an empty slice because activity calls are not recorded.
- Tick callbacks and invariants work through upstream `RegisterDelayedCallback`, but tick-time `FaultConfig` processing creates synthetic targets and does not affect actual activity calls.

The docs have been updated to be honest about these gaps, but the API is still more promising than its behavior.

## Upstream Temporal SDK Constraints

The upstream Go SDK test environment supports public activity testing seams:

- `TestWorkflowEnvironment.RegisterActivity`
- `TestWorkflowEnvironment.RegisterActivityWithOptions`
- `TestWorkflowEnvironment.OnActivity`
- mock return values with the same return types as the activity
- mock replacement functions with the same signature as the activity
- `RegisterDelayedCallback` for workflow-time callbacks

Tempest should avoid relying on fork-only SDK internals or private test-environment activity dispatch internals. Transparent interception of arbitrary activity scheduling would require unsupported internals or a fork. The realistic upstream-compatible design is therefore explicit registration of behavior-aware activity replacements.

## Goals

1. Make activity fault behavior actually usable with upstream Temporal SDK.
2. Preserve existing workflows: workflow code should continue to call normal Temporal activities by function or string name.
3. Require explicit test setup: tests opt in by registering activities through Tempest's behavior API.
4. Record activity calls with name, user arguments, result, error, timestamp, and simulated latency metadata.
5. Keep docs honest about what is simulated versus what is real Temporal virtual time.
6. Add tests for failures, timeouts, manual injected faults, static success values, and call recording.

## Non-Goals

- Transparent SDK-level activity interception without explicit Tempest registration.
- Forking or patching `go.temporal.io/sdk`.
- Simulating worker crashes, database outages, network partitions, or cluster-level behavior in this increment.
- Sleeping inside activity mocks to emulate latency. Activity mock functions run outside workflow virtual time, so wall-clock sleeps would make tests slow and misleading.
- Fully applying tick-time `FaultConfig` rules to named activities. That can be a follow-up once explicit behavior registration is reliable.

## Proposed API Behavior

### `RegisterActivityWithBehavior`

`RegisterActivityWithBehavior(activity, behavior)` will become the supported activity fault-injection path.

It will:

1. Validate that `behavior.Name` is set.
2. Validate the activity function signature and that the last return value is `error`.
3. Register the activity in Temporal's test environment under `behavior.Name` using `RegisterActivityWithOptions`.
4. Install an `OnActivity(behavior.Name, mock.Anything...)` replacement function with the same signature as the activity.
5. Use the behavior replacement function to apply configured fault behavior and record calls.

Registration must allow multiple behavior activities to be registered before mocks are installed. Temporal's test environment panics if activity registration follows mock setup, so Tempest should defer `OnActivity` setup until `Run`, after callers have registered all activities.

### Activity execution decision order

When an activity registered with behavior is called, Tempest should apply behavior in this order:

1. Record the activity name, user arguments, timestamp, and simulated latency metadata.
2. If a manual activity fault exists for this name, return that error.
3. If `ShouldPanic` is true, panic with a clear simulated panic message.
4. If `TimeoutRate` triggers, return `temporal.NewTimeoutError(...)`.
5. If `FailureRate` triggers, return a configured custom error if available, otherwise a default simulated activity failure.
6. If `ReturnValue` is set or `ErrorOnly` is true, return the static configured success result.
7. Otherwise, call the real activity implementation and record its result or error.

This order makes manual targeted faults deterministic and easy to reason about.

### `ActivityBehavior` fields

Supported semantics:

- `Name`: required; must match the workflow activity name.
- `FailureRate`: seeded probability of returning an activity error.
- `TimeoutRate`: seeded probability of returning a Temporal timeout error.
- `MinLatency` and `MaxLatency`: choose a seeded simulated latency and record it in `ActivityCall.Latency`; do not sleep.
- `CustomErrors`: error pool for simulated failures.
- `ShouldPanic`: panic from the replacement function.
- `ReturnValue`: static successful result for activities that return `(T, error)`.
- `ErrorOnly`: static successful result for activities that return only `error`.

### `ActivityCall` recording

`GetActivityCalls` should return a copy of recorded calls. Calls should include:

- `Name`
- user-level `Args`, excluding the leading `context.Context`
- `Timestamp`
- `Result`, for the first non-error return value when present
- `Error`
- `Latency`

Because activity mocks run in a separate goroutine from workflow code, call recording should be protected by a mutex.

### Fault history

Manual `InjectActivityFault` already records fault history. Behavior-generated failures and timeouts should also record `FaultRecord` entries so users can inspect why a run failed.

Network delay recording remained limited to recorded metadata in this superseded increment.

## Testing Strategy

Add simulator tests before production changes:

1. `TestRegisterActivityWithBehaviorInjectsFailureAndRecordsCall`
   - Register a workflow that calls `BehaviorActivity`.
   - Register behavior with `FailureRate: 1` and a custom error.
   - Run the workflow.
   - Assert workflow error contains the custom error.
   - Assert one activity call is recorded with the expected name, args, and error.

2. `TestRegisterActivityWithBehaviorAppliesManualActivityFault`
   - Register behavior with a static success return.
   - Call `InjectActivityFault("BehaviorActivity", err)` before `Run`.
   - Assert workflow observes the manual error.
   - Assert the call is recorded.

3. `TestRegisterActivityWithBehaviorInjectsTimeout`
   - Register behavior with `TimeoutRate: 1`.
   - Assert workflow fails with timeout text.
   - Assert the recorded call error satisfies `temporal.IsTimeoutError`.

4. `TestRegisterActivityWithBehaviorReturnsStaticValueAndRecordsLatency`
   - Register behavior with `ReturnValue`, `MinLatency`, and `MaxLatency`.
   - Assert workflow succeeds.
   - Assert call result and latency bounds are recorded.

5. Existing simulator tests must continue to pass.

Final verification command:

```bash
go test ./...
```

## Documentation and Examples

Update `README.md` to state:

- Fault injection is explicit and behavior-registration based.
- `RegisterActivityWithBehavior` uses upstream Temporal test APIs.
- Simulated latency is metadata, not workflow virtual-time sleeping.
- Transparent SDK-level interception is not supported.

Update `examples/fault-injection/README.md` to show:

- Registering activities through `RegisterActivityWithBehavior`.
- Manual activity fault injection for a real activity name.
- Activity call history output.
- The current roadmap for network, worker, and database fault modeling.

Update `examples/fault-injection/main.go` if useful to demonstrate the supported path. Keep it small and deterministic.

## Rollout Plan

1. Revert any accidental implementation WIP before starting.
2. Commit this design spec.
3. After user approval, write an implementation plan in `docs/superpowers/plans/`.
4. Implement with TDD in small commits.
5. Run `go test ./...` before claiming completion.

## Risks and Mitigations

### Risk: Temporal registration order panic

Temporal panics when activity registration happens after mock setup. Mitigation: store behavior registrations and defer `OnActivity` setup until `Run`, after callers have registered all behavior activities.

### Risk: Reflection mistakes in replacement functions

The replacement function must have the exact same signature as the activity. Mitigation: use `reflect.MakeFunc` from the original activity type and add targeted tests for success, failure, and timeout paths.

### Risk: Misleading latency behavior

Wall-clock sleeping in activity mocks would be slow and would not advance workflow virtual time. Mitigation: record simulated latency metadata only and document it clearly.

### Risk: Overpromising fault coverage

Tempest still will not model full Temporal worker or cluster failure semantics. Mitigation: docs should describe the explicit upstream-compatible scope and keep broader chaos behavior in the roadmap.
