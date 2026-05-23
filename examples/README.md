# Tempest Examples

This directory contains examples demonstrating Tempest's deterministic simulation testing capabilities for Temporal workflows.

## Getting Started

Run all examples with the normal Go test runner:

```bash
go test ./examples/...
```

If you're new to Tempest, start with the [basic example](./basic/).

## Examples

### [Basic](./basic/)

**Start here** - Demonstrates fundamental Tempest concepts:

- Simple workflow simulation
- Deterministic execution with seeded randomness
- Scenario campaigns as Go subtests
- Behavioral property reporting

### [Payment Processing](./payment-processing/)

**Complex workflows** - Shows a payment processing saga:

- Multi-step workflow with compensation logic
- Deterministic activity behavior
- Typed result properties
- Business-level state validation

### [Fault Injection](./fault-injection/)

**Advanced testing** - Shows fault injection patterns:

- Explicit activity fault injection
- Virtual activity latency
- Fault history and reproducibility
- Business status properties under failure

### [Race Condition](./race-condition/)

**State safety** - Shows scenario testing for shared inventory behavior:

- Workflow arguments with `WithArgs`
- Per-run shared state reset
- Real activity registration
- Inventory safety properties

## Key Concepts

### Deterministic Simulation Testing (DST)

Tempest leverages Temporal's built-in determinism to enable comprehensive testing:

- **Reproducible**: Same seed produces identical results
- **CI-friendly**: Examples run with ordinary `go test` commands
- **Business-focused**: Properties assert behavior rather than implementation call counts
- **Realistic**: Domain-specific faults and failure modes can be modeled explicitly

### Scenario API

Examples use `tempest.NewScenario` to configure workflows, activities, seeds, run counts, and properties in tests. No separate `main.go` is required.

### Behavioral Properties

Validate domain logic correctness with properties:

```go
tempest.NewScenario(t, workflow.Process).
    WithProperty(tempest.RunProperty("business rule holds", func(run tempest.RunResult) error {
        // Assert workflow-visible behavior here.
        return nil
    })).
    Run()
```

## Running Examples

```bash
go test ./examples/...
```

## Next Steps

After exploring these examples:

1. **Adapt for your workflows** - Use these patterns with your own Temporal workflows.
2. **Add business properties** - Define domain-specific validation rules.
3. **Configure fault injection** - Model realistic failure modes for your environment.
4. **Integrate with CI/CD** - Run scenarios as part of your test suite.

## Learn More

- [Tempest Documentation](../README.md)
- [Temporal Samples](https://github.com/temporalio/samples-go) - More Temporal workflow patterns
- [TigerBeetle](https://github.com/tigerbeetle/tigerbeetle) - Inspiration for deterministic testing
