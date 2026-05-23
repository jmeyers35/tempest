# Basic Tempest Example

This example demonstrates running a Tempest scenario through the normal Go test runner.

## What it shows

- A workflow under deterministic simulation
- A multi-run scenario campaign
- Per-run Go subtests
- Behavioral property reporting

## Files

- `workflow.go` - A simple workflow that returns an updated account balance
- `basic_test.go` - Tempest scenario setup and properties

## How to run

```bash
go test ./examples/basic
```

## Key concepts

- No separate `main.go` is required.
- Scenarios run in CI with ordinary `go test` commands.
- Seeds make failures reproducible.
- Properties assert behavior rather than implementation call counts.
