package simulator

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

func sleepingWorkflow(ctx workflow.Context) error {
	return workflow.Sleep(ctx, time.Hour)
}

func failingWorkflow(ctx workflow.Context) error {
	return errors.New("workflow failed intentionally")
}

func loopingSleepWorkflow(ctx workflow.Context) error {
	for {
		if err := workflow.Sleep(ctx, time.Hour); err != nil {
			return err
		}
	}
}

func behaviorActivityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: 1,
		},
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

type finalInvariantWorkflow struct {
	valid bool
}

func (wf *finalInvariantWorkflow) sleepThenViolateInvariant(ctx workflow.Context) error {
	if err := workflow.Sleep(ctx, time.Hour); err != nil {
		return err
	}
	wf.valid = false
	return nil
}

func TestRunCompletesWorkflowThatSleepsUsingUpstreamTimeSkipping(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)

	err = sim.Run(sleepingWorkflow)
	require.NoError(t, err)
	require.True(t, sim.testenv.IsWorkflowCompleted())
	require.NotEmpty(t, sim.GetEventHistory())
}

func TestRunReturnsInvariantFailureAfterWorkflowCompletion(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)

	wf := &finalInvariantWorkflow{valid: true}
	sim.RegisterWorkflow(wf.sleepThenViolateInvariant)
	sim.RegisterInvariant(wf.sleepThenViolateInvariant, Invariant{
		Name: "final invariant failure",
		Check: func() bool {
			return wf.valid
		},
	})

	err = sim.Run(wf.sleepThenViolateInvariant)
	require.Error(t, err)
	require.Contains(t, err.Error(), "invariant check failed after workflow completion")

	var invariantErr *InvariantFailureError
	require.ErrorAs(t, err, &invariantErr)
	require.Equal(t, "final invariant failure", invariantErr.InvariantName)
	require.Equal(t, time.Unix(0, 0).UTC().Add(time.Hour), invariantErr.Timestamp)
}

func TestRunReturnsInvariantFailureFromScheduledTick(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)
	sim.RegisterInvariant(sleepingWorkflow, Invariant{
		Name: "deliberate invariant failure",
		Check: func() bool {
			return false
		},
	})

	err = sim.Run(sleepingWorkflow)
	require.Error(t, err)

	var invariantErr *InvariantFailureError
	require.ErrorAs(t, err, &invariantErr)
	require.Equal(t, "deliberate invariant failure", invariantErr.InvariantName)
}

func TestRunStopsAtMaxTicks(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 2

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(loopingSleepWorkflow)

	err = sim.Run(loopingSleepWorkflow)
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulation stopped at max ticks: 2")
	require.Equal(t, 2, sim.ticks)
}

func TestRunReturnsWorkflowError(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.TickIncrement = time.Minute
	config.MaxTicks = 10

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(failingWorkflow)

	err = sim.Run(failingWorkflow)
	require.Error(t, err)
	require.Contains(t, err.Error(), "workflow failed intentionally")
}

func TestRegisterActivityWithBehaviorInjectsFailureAndRecordsCall(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:         "BehaviorActivity",
		FailureRate:  1,
		CustomErrors: []error{errors.New("simulated processor failure")},
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulated processor failure")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "BehaviorActivity", calls[0].Name)
	require.Equal(t, []any{"payment-1"}, calls[0].Args)
	require.Error(t, calls[0].Error)
	require.Contains(t, calls[0].Error.Error(), "simulated processor failure")
}

func TestRegisterActivityWithBehaviorAppliesManualActivityFault(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "ok",
	})
	require.NoError(t, err)
	sim.InjectActivityFault("BehaviorActivity", errors.New("bank API unavailable"))

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "bank API unavailable")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Error(t, calls[0].Error)
}

func TestRegisterActivityWithBehaviorInjectsTimeout(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		TimeoutRate: 1,
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulated activity timeout")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Error(t, calls[0].Error)
	require.True(t, temporal.IsTimeoutError(calls[0].Error))
}

func TestRegisterActivityWithBehaviorReturnsStaticValueAndRecordsLatency(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  10 * time.Millisecond,
		MaxLatency:  20 * time.Millisecond,
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.NoError(t, err)

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "approved", calls[0].Result)
	require.NoError(t, calls[0].Error)
	require.GreaterOrEqual(t, calls[0].Latency, 10*time.Millisecond)
	require.LessOrEqual(t, calls[0].Latency, 20*time.Millisecond)
}

func TestRegisterActivityBehaviorWithoutImplementationDoesNotBlockRun(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 120

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)
	sim.RegisterActivityBehavior(ActivityBehavior{Name: "metadata-only", FailureRate: 1})

	err = sim.Run(sleepingWorkflow)
	require.NoError(t, err)
}

func TestRegisterActivityWithBehaviorRecordsCallWhenActivityPanics(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(behaviorActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ShouldPanic: true,
	})
	require.NoError(t, err)

	err = sim.Run(behaviorActivityWorkflow, "payment-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "simulated panic in activity BehaviorActivity")

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "BehaviorActivity", calls[0].Name)
	require.Equal(t, []any{"payment-1"}, calls[0].Args)
}

func TestTemporalSDKResolvesToUpstreamModule(t *testing.T) {
	cmd := exec.Command("go", "list", "-m", "go.temporal.io/sdk")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))

	resolved := strings.TrimSpace(string(output))
	require.Contains(t, resolved, "go.temporal.io/sdk v")
	require.NotContains(t, resolved, "=> ./sdk-go")
}
