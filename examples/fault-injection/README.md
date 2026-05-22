# Fault Injection Example

This example demonstrates Tempest's current fault configuration and history reporting alongside normal Temporal activity execution. Full automatic activity fault behavior is follow-up work.

## What it shows

- Configuring multiple fault types (activity errors, timeouts, network delays)
- Manual fault injection for specific test scenarios
- Fault history output for debugging and reproducibility
- A Temporal workflow executing real registered activities
- Integration with business invariant checks

## Current scope

The simulator records configured and manually injected faults so runs are reproducible and inspectable. The registered activities in this example execute their real implementations; automatic interception of activity calls to apply configured failure, timeout, and latency behavior is not yet complete.

## Files

- `main.go` - Fault configuration, workflow/activity registration, and result reporting
- `workflow.go` - Payment workflow with upstream-required activity timeouts
- `activities.go` - Real activity implementations used by the example

## How to run

```bash
go run examples/fault-injection/*.go
```

## Configuration examples

### Probabilistic fault configuration

```go
config.FaultConfigs = []simulator.FaultConfig{
    {
        Type:        simulator.FaultActivityError,
        Probability: 0.05,
    },
    {
        Type:        simulator.FaultNetworkDelay,
        Probability: 0.1,
    },
}
```

### Manual fault injection

```go
sim.InjectActivityFault("bank_api_call", errors.New("bank API unavailable"))
sim.InjectNetworkDelay("database_connection", 2*time.Second)
```

## Expected output

The simulation shows:

- Workflow result and payment status
- Random call and event counts
- Fault history for configured/manual injected faults
- Recent simulation events

## Key concepts

- **Deterministic reproduction**: same seed produces identical fault history
- **Registered activities**: workflows run through Temporal's test environment using real activities
- **Business logic focus**: invariants check workflow-visible state
- **Roadmap**: automatic activity failure, timeout, latency injection, and detailed activity monitoring
