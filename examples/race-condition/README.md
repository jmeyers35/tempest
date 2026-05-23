# Race Condition Example

This example demonstrates Tempest's scenario API against an inventory workflow that is written to illustrate check-then-act ordering risks.

## What it shows

- Passing workflow arguments with `WithArgs`
- Registering real activities with `WithActivity`
- Resetting shared test state before each scenario run
- A behavioral property that inventory counts never become negative

## The bug being modeled

The workflow checks inventory before reserving it. In a real concurrent system, another worker could reserve the same items between those steps. This example keeps the test inputs CI-friendly while preserving the scenario syntax used to assert inventory safety.

## Files

- `race_condition_test.go` - Tempest scenario setup and inventory property
- `workflow.go` - Batch order workflow
- `activities.go` - Shared inventory activity implementations

No separate `main.go` is required; the example runs through the normal Go test runner.

## How to run

```bash
go test ./examples/race-condition
```

## Key concepts

- Scenarios run as normal Go tests and can be included in CI.
- Shared state is reset for each run to keep seeds reproducible.
- Properties assert behavior rather than implementation call counts.
