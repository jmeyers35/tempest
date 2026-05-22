# Unfork Temporal SDK Design

## Context

Tempest currently depends on a local `sdk-go` submodule through this `go.mod` replacement:

```go
replace go.temporal.io/sdk => ./sdk-go
```

The fork contains a custom commit, `457a9146 add support for granular time controls`, that adds public test-environment methods used by Tempest today:

- `SetAutoSkipTime(false)`
- `AdvanceTime(duration)`

That fork is based near Temporal Go SDK `v1.33.0`. The goal is to prove Tempest can be implemented against the latest upstream Temporal Go SDK without carrying a private SDK fork.

## Goal

Run Tempest against the latest upstream `go.temporal.io/sdk` module with no local SDK replacement, while preserving the current simulator API shape as much as possible.

This is a compatibility spike, not a full DST framework rewrite. The spike should establish a maintainable upstream-SDK foundation for later fault-injection and scenario-generation work.

## Non-goals

- Do not implement full activity fault injection in this spike.
- Do not implement network partitions, worker crashes, or database-unavailable modeling in this spike.
- Do not redesign the public Tempest API beyond what is needed to remove the fork.
- Do not keep compatibility with the fork-only manual `AdvanceTime` API.

## Approach

Use upstream Temporal Go SDK test-suite primitives instead of fork-only granular time controls.

Tempest will stop manually advancing SDK time from an external event loop. Instead, it will schedule simulator ticks through upstream `TestWorkflowEnvironment.RegisterDelayedCallback`. Temporal's test environment will continue to own workflow time progression.

The current public `Run(wf, args...)` flow should remain recognizable:

1. Validate workflow inputs.
2. Register or schedule periodic simulator ticks.
3. Execute the workflow in the test environment.
4. On each tick callback:
   - increment the simulator tick count,
   - record a tick event,
   - process currently modeled fault decisions,
   - run registered invariants,
   - capture the first tick/invariant error for `Run` to return.
5. After execution, surface the workflow error from `GetWorkflowError` if there was no earlier simulator error.

## Dependency changes

Update `go.mod` to use the latest upstream Temporal Go SDK and remove the local replacement:

```go
// remove
replace go.temporal.io/sdk => ./sdk-go
```

The `sdk-go` submodule should no longer be required for builds or tests. Removing the submodule from the repository can be a follow-up cleanup once the spike is proven.

## Simulator time model

Current model:

- Tempest owns an event queue.
- Each tick calls fork-only `AdvanceTime`.
- Auto-skip is disabled through fork-only `SetAutoSkipTime(false)`.

New spike model:

- Temporal's upstream test environment owns time skipping.
- Tempest schedules tick callbacks at deterministic offsets using `RegisterDelayedCallback`.
- `SetStartTime` may be used to make `workflow.Now(ctx)` deterministic.
- Tempest records simulator tick timestamps from the deterministic configured start time plus `tick * TickIncrement`, not from wall-clock time.

This reduces manual scheduling control, but it avoids unsupported SDK internals and keeps DST behavior based on public APIs.

## Error handling

`Run` should return errors in this priority order:

1. Workflow input validation error.
2. Simulator tick/invariant error captured during a delayed callback.
3. Temporal workflow error from `testenv.GetWorkflowError()`.
4. `nil` when the workflow completed successfully and no simulator error occurred.

This fixes the current behavior where failed workflows can appear successful because `Run` returns `nil` once the workflow is marked completed.

## Testing plan for the spike

Add focused tests under `pkg/simulator`:

1. **Upstream SDK sleep progression**
   - A workflow sleeps for simulated time and completes.
   - The test proves no fork-only `AdvanceTime` method is needed.

2. **Invariant callback execution**
   - A workflow long enough to allow at least one scheduled tick.
   - An invariant deliberately fails.
   - `Run` returns an `InvariantFailureError`.

3. **Workflow error propagation**
   - A workflow returns an error.
   - `Run` returns that error.

4. **Module resolution check**
   - `go list -m go.temporal.io/sdk` should resolve to an upstream module version, not `./sdk-go`.

## Follow-up work after the spike

Once Tempest builds and runs against upstream SDK, implement the actual DST features using public SDK APIs:

- Dynamic activity behavior through `OnActivity(...).Return(func(...) ...)`.
- Activity call recording.
- Activity failure and timeout modeling.
- Seeded scenario loops.
- Better workflow/activity naming.
- Query-based invariant observation for workflows that expose state through query handlers.

## Risks and mitigations

### Risk: callback scheduling is less granular than forked `AdvanceTime`

Mitigation: treat this spike as a model-based DST harness. Use upstream delayed callbacks for deterministic observation points instead of trying to control every SDK time transition.

### Risk: invariant checks run only while the workflow remains active

Mitigation: document this behavior and add tests around expected tick timing. Later work can support final invariant checks after workflow completion.

### Risk: existing examples depend on current quirks

Mitigation: prioritize `pkg/simulator` tests first. Examples can be updated after the upstream-SDK foundation is working.

## Success criteria

- `go.mod` has no local `replace go.temporal.io/sdk => ./sdk-go` directive.
- The project builds against latest upstream Temporal Go SDK.
- New simulator tests pass.
- Current examples either run or have clearly documented follow-up issues unrelated to SDK forking.
- No code imports the local `sdk-go` tree.
