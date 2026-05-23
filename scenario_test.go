package tempest

import (
	"context"
	"errors"
	"os"
	"os/exec"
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

func panicWorkflow(ctx workflow.Context) error {
	panic("boom")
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

func missingActivityWorkflow(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})

	return workflow.ExecuteActivity(ctx, "MissingActivity").Get(ctx, nil)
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

func TestScenarioRunExecutesOneSubtestPerRun(t *testing.T) {
	seen := make([]int, 0)

	NewScenario(t, successfulWorkflow).
		WithSeed(12345).
		WithRuns(3).
		WithArgs(paymentRequest{Amount: 100}).
		WithProperty(RunProperty("record run", func(run RunResult) error {
			seen = append(seen, run.RunIndex)
			require.Equal(t, "completed", decodePaymentResult(t, run).Status)
			return nil
		})).
		Run()

	require.Equal(t, []int{0, 1, 2}, seen)
}

func TestScenarioRunUsesDerivedSeeds(t *testing.T) {
	baseSeeds := make([]uint64, 0)
	seen := make([]uint64, 0)

	NewScenario(t, successfulWorkflow).
		WithSeed(12345).
		WithRuns(2).
		WithArgs(paymentRequest{Amount: 100}).
		WithProperty(RunProperty("record seed", func(run RunResult) error {
			baseSeeds = append(baseSeeds, run.BaseSeed)
			seen = append(seen, run.Seed)
			return nil
		})).
		Run()

	require.Equal(t, []uint64{uint64(12345), uint64(12345)}, baseSeeds)
	require.Equal(t, []uint64{deriveRunSeed(12345, 0), deriveRunSeed(12345, 1)}, seen)
}

func TestScenarioRunInstallsDefaultNoErrorProperty(t *testing.T) {
	NewScenario(t, successfulWorkflow).
		WithSeed(12345).
		WithArgs(paymentRequest{Amount: 100}).
		Run()
}

func TestScenarioRunPropertyCanAssertWorkflowError(t *testing.T) {
	NewScenario(t, workflowReturnsError).
		WithSeed(12345).
		WithProperty(RunProperty("expected workflow error", func(run RunResult) error {
			require.Error(t, run.WorkflowError)
			require.Contains(t, run.WorkflowError.Error(), "workflow failed")
			return nil
		})).
		Run()
}

func TestScenarioRunPropertyCanAssertWorkflowPanic(t *testing.T) {
	NewScenario(t, panicWorkflow).
		WithSeed(12345).
		WithProperty(RunProperty("expected workflow panic", func(run RunResult) error {
			require.Error(t, run.WorkflowError)
			require.Contains(t, run.WorkflowError.Error(), "boom")
			return nil
		})).
		Run()
}

func TestScenarioRunFailsOnMissingActivityHarnessError(t *testing.T) {
	if os.Getenv("TEMPEST_MISSING_ACTIVITY_HELPER") == "1" {
		NewScenario(t, missingActivityWorkflow).
			WithSeed(12345).
			WithProperty(RunProperty("ignore workflow error", func(RunResult) error {
				return nil
			})).
			Run()
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestScenarioRunFailsOnMissingActivityHarnessError$")
	cmd.Env = append(os.Environ(), "TEMPEST_MISSING_ACTIVITY_HELPER=1")
	output, err := cmd.CombinedOutput()

	require.Error(t, err, "missing activity should fail the scenario before custom properties can swallow it")
	require.Contains(t, string(output), "MissingActivity")
}

func TestScenarioRunKeepsWorkflowNameDistinctFromScenarioName(t *testing.T) {
	NewScenario(t, successfulWorkflow).
		WithName("payment campaign").
		WithSeed(12345).
		WithArgs(paymentRequest{Amount: 100}).
		WithProperty(RunProperty("assert names", func(run RunResult) error {
			require.Equal(t, "payment campaign", run.ScenarioName)
			require.Contains(t, run.WorkflowName, "successfulWorkflow")
			require.NotEqual(t, run.ScenarioName, run.WorkflowName)
			return nil
		})).
		Run()
}

func TestScenarioRunRegistersActivityBehavior(t *testing.T) {
	NewScenario(t, activityWorkflow).
		WithSeed(12345).
		WithArgs("payment-1").
		WithActivityBehavior(behaviorActivity, ActivityBehavior{
			Name:        "BehaviorActivity",
			ReturnValue: "approved",
		}).
		WithProperty(ResultProperty[string]("returns modeled activity result", func(run TypedRunResult[string]) error {
			require.Equal(t, "approved", run.Result)
			require.Len(t, run.Trace.ActivityCalls, 1)
			require.Equal(t, "BehaviorActivity", run.Trace.ActivityCalls[0].Name)
			return nil
		})).
		Run()
}

func TestScenarioRunRecordsActivityFaultsInTrace(t *testing.T) {
	NewScenario(t, activityWorkflow).
		WithSeed(12345).
		WithArgs("payment-1").
		WithActivityBehavior(behaviorActivity, ActivityBehavior{
			Name:         "BehaviorActivity",
			FailureRate:  1,
			CustomErrors: []error{errors.New("processor unavailable")},
		}).
		WithProperty(RunProperty("workflow observes modeled activity failure", func(run RunResult) error {
			require.Error(t, run.WorkflowError)
			require.Contains(t, run.WorkflowError.Error(), "processor unavailable")
			require.Len(t, run.Trace.ActivityCalls, 1)
			require.Error(t, run.Trace.ActivityCalls[0].Error)
			return nil
		})).
		Run()
}

func decodePaymentResult(t *testing.T, run RunResult) paymentResult {
	t.Helper()
	var result paymentResult
	require.NoError(t, run.WorkflowResult(&result))
	return result
}
