# Fault Injection Example

This example demonstrates Tempest's supported explicit activity fault behavior using the upstream Temporal Go SDK test environment.

## What it shows

- Registering activities with `RegisterActivityWithBehavior`
- Manual activity fault injection for a named activity
- Activity call history, including arguments, errors, and virtual latency
- Fault history output for debugging and reproducibility
- Integration with business invariant checks

## Current scope

Tempest does not transparently intercept Temporal SDK internals. Instead, tests opt in by registering activities through `RegisterActivityWithBehavior`, which uses Temporal's public `TestWorkflowEnvironment.OnActivity` mocking seam. This supports injected activity errors, timeout errors, static results, custom errors, and call recording while remaining compatible with upstream `go.temporal.io/sdk`.

Simulated latency delays activity completion in Temporal test virtual time and is also recorded in `ActivityCall.Latency`. Tempest does not use wall-clock sleep. Positive latency currently requires a guaranteed modeled outcome such as a static return, error-only activity, failure rate set to 1, or timeout rate set to 1; `ShouldPanic`, custom errors alone, probabilistic failures, and real activity fallback with virtual latency are intentionally rejected.

## Files

- `main.go` - Fault configuration, workflow/activity registration, and result reporting
- `workflow.go` - Payment workflow with upstream-required activity timeouts
- `activities.go` - Activity implementations whose signatures are registered by the example; behavior replacements provide the demo results

## How to run

```bash
go run examples/fault-injection/*.go
```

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

## Expected output

The simulation shows:

- Workflow result and payment status
- Random call and event counts
- Observed activity calls and virtual latency
- Fault history for manual injected faults
- Recent simulation events

## Key concepts

- **Deterministic reproduction**: same seed produces identical fault history
- **Registered activities**: workflows run through Temporal's test environment using explicit Tempest behavior replacements
- **Business logic focus**: invariants check workflow-visible state
- **Roadmap**: broader network, worker-crash, and database fault modeling
