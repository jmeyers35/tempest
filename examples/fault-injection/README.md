# Fault Injection Example

This example demonstrates Tempest's scenario API for exercising a payment workflow with explicit activity behavior and injected faults.

## What it shows

- Registering activities with `WithActivityBehavior`
- Manual activity fault injection for a named activity
- Virtual activity latency in Temporal test time
- A behavioral property that accepts known workflow payment statuses

## Files

- `fault_injection_test.go` - Tempest scenario setup and properties
- `workflow.go` - Payment workflow with retries and compensation
- `activities.go` - Activity signatures used by the scenario behavior registrations

No separate `main.go` is required; the example runs through the normal Go test runner.

## How to run

```bash
go test ./examples/fault-injection
```

## Key concepts

- Seeds make injected-fault runs reproducible.
- Activity behavior models failures, static results, and latency without wall-clock sleeps.
- Properties assert behavior rather than implementation call counts.
