# Tempest

**Deterministic Simulation Testing for Temporal Workflows**

Tempest is a testing framework for deterministic Temporal workflow simulation. It currently focuses on reproducible execution, event history, invariant checks, and fault configuration/history, with deeper automatic activity fault injection on the roadmap.

## Why Tempest?

Testing distributed workflows is notoriously difficult. Traditional approaches suffer from:

- **Flaky tests** due to timing and race conditions
- **Limited fault coverage** - can't easily simulate rare failure modes  
- **Non-reproducible failures** that are hard to debug
- **Insufficient business logic validation** under adverse conditions

Tempest solves these problems by providing:

✅ **Deterministic execution** - same seed, same results, every time  
✅ **Fault scenario modeling** - configure and record injected fault scenarios, with automatic activity fault behavior evolving  
✅ **Business invariant validation** - ensure correctness under all conditions  
✅ **Reproducible results** - debug issues with confidence  

## Quick Start

### Installation

```bash
go get github.com/jmeyers35/tempest
```

### Basic Usage

```go
package main

import (
    "context"
    "fmt"
    "time"

    "github.com/jmeyers35/tempest/pkg/simulator"
    "go.temporal.io/sdk/workflow"
)

// Your existing Temporal workflow
func PaymentWorkflow(ctx workflow.Context, amount int) error {
    // Standard Temporal workflow code
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
        StartToCloseTimeout: time.Minute,
    })

    return workflow.ExecuteActivity(ctx, ProcessPayment, amount).Get(ctx, nil)
}

func ProcessPayment(ctx context.Context, amount int) error {
    // Your payment processing logic
    return nil
}

func main() {
    // Configure the simulator
    config := simulator.DefaultConfig()
    config.Seed = 12345
    config.TickIncrement = 1 * time.Minute

    sim, err := simulator.NewWithConfig(config)
    if err != nil {
        panic(err)
    }

    // Register your workflow and activities
    sim.RegisterWorkflow(PaymentWorkflow)
    sim.RegisterActivity(ProcessPayment)

    paymentAmount := 100

    // Add business invariants
    sim.RegisterInvariant(PaymentWorkflow, simulator.Invariant{
        Name: "payment amount must be positive",
        Check: func() bool {
            return paymentAmount > 0
        },
    })

    // Run the simulation
    if err := sim.Run(PaymentWorkflow, paymentAmount); err != nil {
        panic(err)
    }

    fmt.Println("Simulation completed")
}
```

## Key Features

### 🎯 Deterministic Testing
- **Reproducible results** using seeded randomness
- **Deterministic tick callbacks** at configurable intervals
- **Event-driven simulation** with priority-based scheduling

### 💥 Fault Injection (current + roadmap)  
- **Fault configuration and history** - define fault types and inspect what was injected
- **Manual fault injection** - record targeted activity and network scenarios
- **Activity-level behavior** - activity failure/timeout injection is a follow-up area
- **Network simulation** - richer delay, partition, and connectivity behavior is on the roadmap

### 🔍 Business Logic Validation
- **Invariant checking** - validate business rules at each simulation step
- **Event and fault history tracking** - inspect simulator execution and injected fault records
- **Activity call monitoring** - detailed invocation/result/latency tracking is planned
- **Complete audit trail** - full event history for debugging

### 🏗️ Temporal Integration
- Uses Temporal's `TestWorkflowEnvironment` for isolation
- **Zero code changes** to existing workflows
- **Activity mocking** and behavior configuration
- **Retry policy compatibility** - run workflows that use Temporal retry policies; automatic timeout injection is planned

## Examples

### Basic Workflow Testing

See [`examples/basic/`](examples/basic/) for a complete introductory example.

### Complex Saga Pattern

The [`examples/payment-processing/`](examples/payment-processing/) demonstrates testing a complex payment processing saga with multiple steps, compensation logic, and business invariants.

### Advanced Fault Injection  

The [`examples/fault-injection/`](examples/fault-injection/) shows fault configuration/history reporting alongside normal Temporal activity execution.

## Configuration

### Simulator Configuration

```go
config := simulator.SimulatorConfig{
    Seed:              12345,                // Reproducibility seed
    TickIncrement:     1 * time.Minute,     // Time progression rate
    MaxTicks:          1000,                // Simulation limit
    FailureProbability: 0.1,                // Experimental helper field; not automatically applied
    EnableEventJitter:  true,               // Add timing variation
    FaultConfigs:      []simulator.FaultConfig{...},  // Fault injection rules
}
```

### Activity Behavior Configuration

`RegisterActivityWithBehavior` currently configures static Temporal test mock returns. `ReturnValue` and `ErrorOnly` affect the mock result; failure, timeout, latency, and custom-error fields are planned/experimental metadata and are not automatically applied yet.

```go
sim.RegisterActivityWithBehavior(ProcessPayment, simulator.ActivityBehavior{
    Name:        "ProcessPayment",
    ReturnValue: paymentResult, // Static result returned by the activity mock
    ErrorOnly:   false,         // Set true for activities that return only error

    // Planned/experimental metadata; recorded but not automatically applied today.
    FailureRate:  0.1,
    TimeoutRate:  0.05,
    MinLatency:   50 * time.Millisecond,
    MaxLatency:   200 * time.Millisecond,
    CustomErrors: []error{
        errors.New("insufficient funds"),
        errors.New("invalid payment method"),
    },
})
```

### Business Invariants

```go
sim.RegisterInvariant(PaymentWorkflow, simulator.Invariant{
    Name: "payment state consistency",
    Check: func() bool {
        // Validate business rules
        return paymentState.IsConsistent()
    },
})
```

## Development

### Building and Testing

```bash
# Build all packages
go build ./...

# Run all tests
go test ./...

# Clean up dependencies
go mod tidy
```

### Running Examples

```bash
# Basic example
go run examples/basic/*.go

# Payment processing saga
go run examples/payment-processing/*.go

# Fault injection demo
go run examples/fault-injection/*.go
```

## How It Works

Tempest creates a controlled simulation environment where:

1. **Time is deterministic** — upstream Temporal test time triggers scheduled tick callbacks at configured intervals.
2. **Events are ordered** - priority queue ensures consistent execution
3. **Randomness is seeded** - same seed produces identical results  
4. **Fault configuration/history exists** - automatic activity failure, timeout, latency, and custom-error application is follow-up work
5. **Invariants are checked** - business rules are validated continuously

This approach enables testing scenarios that would be nearly impossible to reproduce reliably in traditional testing environments.

## Use Cases

### Development and Testing
- **Unit testing** workflows with comprehensive coverage
- **Integration testing** with explicit fault-scenario modeling
- **Regression testing** with deterministic results

### Production Readiness
- **Chaos engineering** - validate resilience before deployment
- **Capacity planning** - understand behavior under load and failures
- **Incident prevention** - identify edge cases before they occur

### Debugging and Analysis
- **Root cause analysis** - reproduce issues deterministically
- **Performance testing** - measure latency and throughput
- **Behavioral analysis** - understand workflow execution patterns

## Best Practices

### Test Design
- **Start simple** - begin with basic scenarios before adding complexity
- **Use consistent seeds** - reproduce user-modeled scenarios reliably
- **Define clear invariants** - specify business rules that must always hold
- **Model fault scenarios** - use production data to design explicit fault configurations

### Debugging
- **Use consistent seeds** - reproduce issues reliably during debugging
- **Enable detailed logging** - leverage event history for analysis
- **Isolate failures** - test individual activities and combinations
- **Validate incrementally** - add complexity gradually

### Production Use
- **Automate testing** - integrate into CI/CD pipelines
- **Monitor coverage** - ensure all code paths are tested
- **Update scenarios** - evolve tests as business logic changes
- **Document findings** - share insights with the team

---

**Built with ❤️ for the Temporal community**

For questions, issues, or feature requests, please [open an issue](https://github.com/jmeyers35/tempest/issues) or start a [discussion](https://github.com/jmeyers35/tempest/discussions).
