# Payment Processing Example

This example demonstrates testing a multi-step payment workflow with Tempest's scenario API.

## What it shows

- Multi-step workflow orchestration with compensation logic
- Activity behavior registration for deterministic activity results
- A typed result property for successful payment behavior
- Payment state validation at the business level

## Business logic

The payment workflow implements a payment processing saga:

1. Validate the customer
2. Reserve funds
3. Process the charge with retries
4. Send best-effort notifications
5. Update the merchant account

## Files

- `payment_processing_test.go` - Tempest scenario setup and properties
- `workflow.go` - Payment processing workflow
- `activities.go` - Payment activity implementations and signatures

No separate `main.go` is required; the example runs through the normal Go test runner.

## How to run

```bash
go test ./examples/payment-processing
```

## Key concepts

- Scenarios run in CI with ordinary `go test` commands.
- Activity behavior keeps the example deterministic and focused on workflow behavior.
- Properties assert business outcomes rather than implementation call counts.
