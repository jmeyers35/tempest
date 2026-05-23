# Tempest

**Deterministic Simulation Testing for Temporal Workflows**

Tempest is a testing framework for deterministic Temporal workflow simulation. It currently focuses on reproducible execution, event history, invariant checks, and explicit activity fault behavior built on Temporal's upstream test environment.

## Why Tempest?

Testing distributed workflows is notoriously difficult. Traditional approaches suffer from:

- **Flaky tests** due to timing and race conditions
- **Limited fault coverage** - can't easily simulate rare failure modes  
- **Non-reproducible failures** that are hard to debug
- **Insufficient business logic validation** under adverse conditions

Tempest solves these problems by providing:

✅ **Deterministic execution** - same seed, same results, every time  
✅ **Fault scenario modeling** - configure explicit activity behavior and record injected fault scenarios\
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
- **Explicit activity behavior** - register activities with failure rates, timeout rates, static results, custom errors, and virtual-time latency
- **Manual activity faults** - inject targeted errors for activities registered with `RegisterActivityWithBehavior`
- **Fault and activity history** - inspect injected faults and observed activity calls
- **Network simulation** - richer delay, partition, and connectivity behavior is on the roadmap

### 🔍 Business Logic Validation
- **Invariant checking** - validate business rules at each simulation step
- **Event and fault history tracking** - inspect simulator execution and injected fault records
- **Activity call monitoring** - invocation/result/error/latency history is recorded for activities registered with behavior
- **Complete audit trail** - full event history for debugging

### 🏗️ Temporal Integration
- Uses Temporal's `TestWorkflowEnvironment` for isolation
- **Zero code changes** to existing workflows
- **Activity mocking** and behavior configuration through upstream Temporal test APIs
- **Retry policy compatibility** - run workflows that use Temporal retry policies and explicit injected activity errors/timeouts

## Examples

### Basic Workflow Testing

See [`examples/basic/`](examples/basic/) for a complete introductory example.

### Complex Saga Pattern

The [`examples/payment-processing/`](examples/payment-processing/) demonstrates testing a complex payment processing saga with multiple steps, compensation logic, and business invariants.

### Advanced Fault Injection  

The [`examples/fault-injection/`](examples/fault-injection/) shows explicit activity behavior, manual faults, and activity/fault history reporting.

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

`RegisterActivityWithBehavior` is the supported fault-injection path. It registers the activity under `Name` and installs an upstream Temporal `TestWorkflowEnvironment.OnActivity` replacement. Workflows do not need code changes, but tests must opt in by registering activities through Tempest's behavior API.

```go
sim.RegisterActivityWithBehavior(ProcessPayment, simulator.ActivityBehavior{
    Name:        "ProcessPayment", // Name used by workflow.ExecuteActivity
    ReturnValue: paymentResult,    // Static successful result; omit to call the real activity
    ErrorOnly:   false,            // Set true for activities that return only error

    FailureRate: 0.1,  // Seeded chance to return an activity error
    TimeoutRate: 0.05, // Seeded chance to return a Temporal timeout error

    // Latency delays activity completion in Temporal test virtual time.
    // Tempest does not use wall-clock sleep. Configure latency greater than
    // the workflow's activity timeout to exercise the workflow-visible timeout path.
    MinLatency: 50 * time.Millisecond,
    MaxLatency: 200 * time.Millisecond,

    CustomErrors: []error{
        errors.New("insufficient funds"),
        errors.New("invalid payment method"),
    },
})

sim.InjectActivityFault("ProcessPayment", errors.New("processor unavailable"))
```

Positive latency currently requires a guaranteed modeled outcome such as `ReturnValue`, `ErrorOnly`, `FailureRate` set to `1`, or `TimeoutRate` set to `1`. `ShouldPanic` and real activity fallback with virtual latency are intentionally rejected so activity side effects are not executed immediately while completion is delayed.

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
go test ./examples/basic

# Payment processing saga
go test ./examples/payment-processing

# Fault injection demo
go test ./examples/fault-injection

# All examples
go test ./examples/...
```

## How It Works

Tempest creates a controlled simulation environment where:

1. **Time is deterministic** — upstream Temporal test time triggers scheduled tick callbacks at configured intervals.
2. **Events are ordered** - priority queue ensures consistent execution
3. **Randomness is seeded** - same seed produces identical results  
4. **Fault behavior is explicit** - activities registered with `RegisterActivityWithBehavior` can receive seeded failures, timeout errors, manual faults, static returns, and virtual-time latency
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
