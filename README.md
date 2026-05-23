# Tempest

**Deterministic scenario testing for Temporal workflows with `go test`**

Tempest is a Go testing framework for Temporal workflows. It lets you write normal `*_test.go` files, run them with the standard Go test runner, execute deterministic multi-run campaigns, inject activity behavior, and check workflow behavior with properties.

## Why Tempest?

Testing distributed workflows is notoriously difficult. Traditional approaches suffer from:

- **Flaky tests** due to timing and race conditions
- **Limited fault coverage** — rare failure modes are hard to exercise on demand
- **Non-reproducible failures** that are hard to debug
- **Insufficient business behavior validation** under adverse conditions

Tempest helps by providing:

✅ **Normal Go tests** — no separate `main` file or custom runner required  
✅ **Deterministic execution** — same seed and run index produce the same modeled behavior  
✅ **Multi-run campaigns** — run a scenario many times as per-run subtests  
✅ **Fault scenario modeling** — configure explicit activity behavior and injected faults  
✅ **Behavioral properties** — assert the business outcomes that must hold for each run  
✅ **Reproducible traces** — inspect activity calls, faults, and events when a property fails

## Quick Start

### Installation

```bash
go get github.com/jmeyers35/tempest
```

### Write a scenario test

Create a normal Go test file such as `payment_scenario_test.go`. There is no `package main`, no `main()` function, and no `go run` step — Tempest scenarios run under `go test`.

```go
package payment_test

import (
    "context"
    "fmt"
    "testing"
    "time"

    "github.com/jmeyers35/tempest"
    "go.temporal.io/sdk/workflow"
)

type PaymentResult struct {
    Status string
}

func PaymentWorkflow(ctx workflow.Context, amount int) (PaymentResult, error) {
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
        StartToCloseTimeout: time.Minute,
    })

    var result PaymentResult
    if err := workflow.ExecuteActivity(ctx, ProcessPayment, amount).Get(ctx, &result); err != nil {
        return PaymentResult{}, err
    }
    return result, nil
}

func ProcessPayment(ctx context.Context, amount int) (PaymentResult, error) {
    return PaymentResult{Status: "completed"}, nil
}

func TestPaymentScenario(t *testing.T) {
    tempest.NewScenario(t, PaymentWorkflow).
        WithName("payment happy-path campaign").
        WithSeed(12345).
        WithRuns(100).
        WithArgs(100).
        WithActivityBehavior(ProcessPayment, tempest.ActivityBehavior{
            Name:        "ProcessPayment",
            ReturnValue: PaymentResult{Status: "completed"},
        }).
        WithProperty(tempest.ResultProperty[PaymentResult]("payment reaches terminal status", func(run tempest.TypedRunResult[PaymentResult]) error {
            switch run.Result.Status {
            case "completed", "failed":
                return nil
            default:
                return fmt.Errorf("unexpected payment status %q", run.Result.Status)
            }
        })).
        Run()
}
```

Run the scenario with the Go test runner:

```bash
go test ./...
```

Tempest creates one subtest per run, for example `run-000_seed-...`, `run-001_seed-...`, and so on. If a run fails, the failure report includes the scenario name, run index, base seed, derived run seed, workflow error, activity calls, injected faults, and recent events.

## Key Features

### 🎯 Go test scenario API

- Write scenarios in ordinary `*_test.go` files
- Run with `go test`, `go test ./...`, or your existing CI test command
- Use per-run subtests for clear pass/fail output and focused reruns
- Keep workflow code unchanged; register behavior from the test

### 🔁 Deterministic campaigns

- Set a campaign seed with `WithSeed`
- Run one scenario many times with `WithRuns`
- Derive stable per-run seeds from the base seed and run index
- Reproduce modeled activity behavior and fault choices with the same base seed and run index

### 💥 Fault and activity behavior modeling

- Register activity behavior with failure rates, timeout rates, static return values, custom errors, and virtual-time latency
- Inject targeted activity faults when a scenario needs a specific failure path
- Capture activity call and fault history for debugging
- Exercise workflows that use Temporal retry policies and activity timeouts

### 🔍 Behavioral properties

- Define scenario checks with `WithProperty`
- Decode typed workflow results with `ResultProperty[T]`
- Inspect full run metadata with `RunProperty`
- Check business outcomes, terminal states, compensation behavior, emitted effects, and modeled trace data
- Get a default "workflow completes without error" property when no custom property is registered

### 🏗️ Temporal integration

- Uses Temporal's `TestWorkflowEnvironment` for isolated workflow execution
- Requires zero code changes to existing workflow implementations
- Uses Temporal activity mocking and virtual time under the hood
- Supports normal Temporal workflow and activity signatures

## Examples

The example directories are normal Go test packages:

```bash
# Basic scenario
go test ./examples/basic

# Payment processing saga
go test ./examples/payment-processing

# Fault injection demo
go test ./examples/fault-injection

# Race-condition scenario
go test ./examples/race-condition

# All examples
go test ./examples/...
```

See:

- [`examples/basic/`](examples/basic/) for an introductory scenario
- [`examples/payment-processing/`](examples/payment-processing/) for a multi-step payment saga with compensation checks
- [`examples/fault-injection/`](examples/fault-injection/) for activity behavior, manual faults, and trace inspection
- [`examples/race-condition/`](examples/race-condition/) for campaign-style exploration of ordering-sensitive behavior

## Scenario API

A scenario starts with a workflow and is configured with builder methods:

```go
tempest.NewScenario(t, MyWorkflow).
    WithName("checkout campaign").
    WithSeed(8675309).
    WithRuns(50).
    WithArgs(orderID).
    WithActivity(ProcessInventory).
    WithActivityBehavior(ChargePayment, tempest.ActivityBehavior{
        Name:        "ChargePayment",
        ReturnValue: ChargeResult{Approved: true},
        FailureRate: 0.10,
        TimeoutRate: 0.02,
    }).
    WithProperty(tempest.RunProperty("no unexpected activity failures", func(run tempest.RunResult) error {
        if run.WorkflowError != nil {
            return run.WorkflowError
        }
        return nil
    })).
    Run()
```

Common methods:

- `WithName(name)` sets a human-readable scenario name for failure reports.
- `WithSeed(seed)` sets the deterministic campaign seed.
- `WithRuns(n)` runs the scenario `n` times as subtests.
- `WithArgs(args...)` passes workflow arguments.
- `WithActivity(activity)` registers an activity implementation.
- `WithActivityBehavior(activity, behavior)` registers an activity and installs modeled behavior.
- `WithProperty(property)` adds a behavioral check for each run.
- `WithRegister(func(*tempest.Simulator))` allows narrow access to the underlying simulator when a scenario needs lower-level setup.

## Activity Behavior Configuration

`WithActivityBehavior` is the primary scenario fault-modeling path. It registers the activity under `Name` and installs an upstream Temporal `TestWorkflowEnvironment.OnActivity` replacement. Workflows do not need code changes, but tests must opt in by registering activities through Tempest's behavior API.

```go
tempest.NewScenario(t, PaymentWorkflow).
    WithActivityBehavior(ProcessPayment, tempest.ActivityBehavior{
        Name:        "ProcessPayment", // Name used by workflow.ExecuteActivity
        ReturnValue: paymentResult,    // Static successful result; omit to call the real activity
        ErrorOnly:   false,            // Set true for activities that return only error

        FailureRate: 0.10, // Seeded chance to return an activity error
        TimeoutRate: 0.05, // Seeded chance to return a Temporal timeout error

        // Latency delays activity completion in Temporal test virtual time.
        // Configure latency greater than the workflow's activity timeout to
        // exercise the workflow-visible timeout path.
        MinLatency: 50 * time.Millisecond,
        MaxLatency: 200 * time.Millisecond,

        CustomErrors: []error{
            errors.New("insufficient funds"),
            errors.New("invalid payment method"),
        },
    }).
    Run()
```

Positive latency currently requires a guaranteed modeled outcome such as `ReturnValue`, `ErrorOnly`, `FailureRate` set to `1`, or `TimeoutRate` set to `1`. `ShouldPanic` and real activity fallback with virtual latency are intentionally rejected so activity side effects are not executed immediately while completion is delayed.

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

### Justfile shortcuts

```bash
just build
just test
just examples
just check
```

The example Just targets also use `go test`:

```bash
just example-basic
just example-payment
just example-fault
just example-race
```

## How It Works

Tempest creates a controlled Temporal test environment for each scenario run:

1. **A base seed is chosen** from `WithSeed`; if omitted, one is generated from the current time.
2. **A per-run seed is derived** from the base seed and run index.
3. **The workflow and activities are registered** in a fresh simulator instance.
4. **Modeled activity behavior is installed** for registered behavior rules.
5. **The workflow executes under Temporal test virtual time**.
6. **Properties are checked** against the run result and trace.
7. **Failures include reproducible context** including the base seed and derived run seed so the run can be debugged with the same base seed, run index, and inputs.

This approach enables scenario tests that would be difficult to reproduce reliably with wall-clock sleeps, ad hoc mocks, or one-off `main` programs.

## Best Practices

### Test Design

- **Start with one successful run** before adding fault behavior or a large campaign.
- **Use explicit seeds** for scenarios that run in CI.
- **Name properties clearly** so failures describe the violated behavior.
- **Check outcomes, not implementation details** unless the trace is the behavior under test.
- **Model production-relevant faults** with activity behavior rather than random sleeps or external services.

### Debugging

- **Use the reported base seed as `WithSeed(...)`**; the reported run seed is the derived simulator seed for that run, not the value to pass back to `WithSeed`.
- **Rerun the failing subtest/run index** from the failure output, for example `go test -run 'TestPaymentScenario/run-037_seed-...'`.
- **Reduce `WithRuns` temporarily** only when the failing run index is still included.
- **Inspect `run.Trace.ActivityCalls` and `run.Trace.Faults`** inside properties or failure output.
- **Add focused properties incrementally** as you learn which behavior matters.

### CI Usage

- **Run scenarios with `go test ./...`** alongside the rest of your test suite.
- **Keep campaign sizes intentional** so CI remains fast and useful.
- **Promote discovered edge cases** into focused deterministic scenario tests.

---

**Built with ❤️ for the Temporal community**

For questions, issues, or feature requests, please [open an issue](https://github.com/jmeyers35/tempest/issues) or start a [discussion](https://github.com/jmeyers35/tempest/discussions).
