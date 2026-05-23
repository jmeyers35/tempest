package tempest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

type paymentRequest struct {
	Amount int
}

type paymentResult struct {
	Status string
}

func successfulWorkflow(ctx workflow.Context, input paymentRequest) (paymentResult, error) {
	return paymentResult{Status: "completed"}, nil
}

func workflowReturnsError(ctx workflow.Context) error {
	return errors.New("workflow failed")
}

func activityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})

	var result string
	if err := workflow.ExecuteActivity(ctx, "BehaviorActivity", input).Get(ctx, &result); err != nil {
		return "", err
	}
	return result, nil
}

func behaviorActivity(ctx context.Context, input string) (string, error) {
	return "real:" + input, nil
}

func TestNewScenarioRejectsNilWorkflow(t *testing.T) {
	require.Panics(t, func() {
		NewScenario(t, nil)
	})
}

func TestWithRunsRejectsNonPositiveRuns(t *testing.T) {
	require.Panics(t, func() {
		NewScenario(t, successfulWorkflow).WithRuns(0)
	})
}

func TestWithPropertyRejectsNilProperty(t *testing.T) {
	require.Panics(t, func() {
		NewScenario(t, successfulWorkflow).WithProperty(nil)
	})
}

func TestScenarioBuilderStoresConfiguration(t *testing.T) {
	config := DefaultConfig()
	config.TickIncrement = 30 * time.Second

	scenario := NewScenario(t, successfulWorkflow).
		WithName("payment campaign").
		WithSeed(12345).
		WithRuns(3).
		WithArgs(paymentRequest{Amount: 100}).
		WithConfig(config).
		WithProperty(RunProperty("always passes", func(RunResult) error { return nil }))

	require.Equal(t, "payment campaign", scenario.name)
	require.Equal(t, uint64(12345), scenario.seed)
	require.Equal(t, 3, scenario.runs)
	require.Equal(t, 30*time.Second, scenario.config.TickIncrement)
	require.Len(t, scenario.args, 1)
	require.Len(t, scenario.properties, 1)
}
