# Tempest Justfile

# Build the main application
build:
    go build ./...

# Run all tests
test:
    go test ./...

# Clean up module dependencies
tidy:
    go mod tidy

# Run basic example through the Go test runner
example-basic:
    go test ./examples/basic

# Run payment processing example
example-payment:
    go test ./examples/payment-processing

# Run fault injection example
example-fault:
    go test ./examples/fault-injection

# Run race condition example
example-race:
    go test ./examples/race-condition

# Run all examples
examples:
    go test ./examples/...

# Clean build artifacts
clean:
    go clean

# Format code
fmt:
    go fmt ./...

# Vet code for issues
vet:
    go vet ./...

# Run full checks (fmt, vet, test)
check: fmt vet test

# Show available commands
help:
    @just --list
