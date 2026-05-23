package simulator

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

func sleepingWorkflow(ctx workflow.Context) error {
	return workflow.Sleep(ctx, time.Hour)
}

func failingWorkflow(ctx workflow.Context) error {
	return errors.New("workflow failed intentionally")
}

func resultWorkflow(ctx workflow.Context, input string) (string, error) {
	return "result:" + input, nil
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

func latencyActivityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Minute,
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

func shortTimeoutActivityWorkflow(ctx workflow.Context, input string) (string, error) {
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

func heartbeatTimeoutActivityWorkflow(ctx workflow.Context, input string) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Minute,
		HeartbeatTimeout:    time.Minute,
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

func workflowContextActivity(ctx workflow.Context, input string) (string, error) {
	return input, nil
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

func TestWorkflowResultDecodesCompletedWorkflowResult(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(resultWorkflow)

	err = sim.Run(resultWorkflow, "payment-1")
	require.NoError(t, err)

	var result string
	require.NoError(t, sim.WorkflowResult(&result))
	require.Equal(t, "result:payment-1", result)
}

func TestWorkflowErrorReturnsCompletedWorkflowError(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(failingWorkflow)

	err = sim.Run(failingWorkflow)
	require.Error(t, err)
	require.Error(t, sim.WorkflowError())
	require.Contains(t, sim.WorkflowError().Error(), "workflow failed intentionally")
}

func TestGetEventHistoryReturnsCopy(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(sleepingWorkflow)

	require.NoError(t, sim.Run(sleepingWorkflow))

	events := sim.GetEventHistory()
	require.NotEmpty(t, events)
	events[0].Details = "mutated by test"

	require.NotEqual(t, "mutated by test", sim.GetEventHistory()[0].Details)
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

func TestRegisterActivityWithBehaviorLatencyAdvancesVirtualTime(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 20
	config.TickIncrement = time.Minute

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(latencyActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  5 * time.Minute,
		MaxLatency:  5 * time.Minute,
	})
	require.NoError(t, err)

	err = sim.Run(latencyActivityWorkflow, "payment-1")
	require.NoError(t, err)
	require.GreaterOrEqual(t, sim.testenv.Now().UTC(), sim.startTime.Add(5*time.Minute))

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 5*time.Minute, calls[0].Latency)
	require.Equal(t, "approved", calls[0].Result)
	require.NoError(t, calls[0].Error)
}

func TestRegisterActivityWithBehaviorLatencyLongerThanActivityTimeoutFailsWithTimeoutEmulation(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 20
	config.TickIncrement = time.Minute

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(shortTimeoutActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  5 * time.Minute,
		MaxLatency:  5 * time.Minute,
	})
	require.NoError(t, err)

	err = sim.Run(shortTimeoutActivityWorkflow, "payment-1")
	require.Error(t, err)

	var activityErr *temporal.ActivityError
	require.ErrorAs(t, err, &activityErr)
	cause := errors.Unwrap(activityErr)
	require.NotNil(t, cause)
	require.True(t, temporal.IsTimeoutError(cause), "activity error cause = %T: %v", cause, cause)

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 5*time.Minute, calls[0].Latency)
	require.Nil(t, calls[0].Result)
	require.Error(t, calls[0].Error)
	require.True(t, temporal.IsTimeoutError(calls[0].Error), "activity call error = %T: %v", calls[0].Error, calls[0].Error)
}

func TestRegisterActivityWithBehaviorLatencyLongerThanHeartbeatTimeoutFailsWithHeartbeatTimeout(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123
	config.MaxTicks = 20
	config.TickIncrement = time.Minute

	sim, err := NewWithConfig(config)
	require.NoError(t, err)
	sim.RegisterWorkflow(heartbeatTimeoutActivityWorkflow)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  5 * time.Minute,
		MaxLatency:  5 * time.Minute,
	})
	require.NoError(t, err)

	err = sim.Run(heartbeatTimeoutActivityWorkflow, "payment-1")
	require.Error(t, err)

	var activityErr *temporal.ActivityError
	require.ErrorAs(t, err, &activityErr)
	require.True(t, temporal.IsTimeoutError(activityErr.Unwrap()))
	var timeoutErr *temporal.TimeoutError
	require.ErrorAs(t, activityErr.Unwrap(), &timeoutErr)
	require.Equal(t, enumspb.TIMEOUT_TYPE_HEARTBEAT, timeoutErr.TimeoutType())

	calls := sim.GetActivityCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 5*time.Minute, calls[0].Latency)
	require.Nil(t, calls[0].Result)
	require.Error(t, calls[0].Error)
	require.True(t, temporal.IsTimeoutError(calls[0].Error), "activity call error = %T: %v", calls[0].Error, calls[0].Error)
	var callTimeoutErr *temporal.TimeoutError
	require.ErrorAs(t, calls[0].Error, &callTimeoutErr)
	require.Equal(t, enumspb.TIMEOUT_TYPE_HEARTBEAT, callTimeoutErr.TimeoutType())
}

func TestRegisterActivityWithBehaviorRejectsPositiveLatencyWithoutContextContext(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)

	err = sim.RegisterActivityWithBehavior(workflowContextActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		ReturnValue: "approved",
		MinLatency:  time.Minute,
		MaxLatency:  time.Minute,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "virtual activity latency requires context.Context as first argument")
}

func TestRegisterActivityWithBehaviorRejectsLatencyWithoutModeledOutcome(t *testing.T) {
	tests := []struct {
		name     string
		behavior ActivityBehavior
	}{
		{
			name: "no modeled outcome",
			behavior: ActivityBehavior{
				Name:       "BehaviorActivity",
				MinLatency: time.Minute,
				MaxLatency: time.Minute,
			},
		},
		{
			name: "custom errors without failure rate",
			behavior: ActivityBehavior{
				Name:         "BehaviorActivity",
				MinLatency:   time.Minute,
				MaxLatency:   time.Minute,
				CustomErrors: []error{errors.New("processor unavailable")},
			},
		},
		{
			name: "probabilistic failure without static success fallback",
			behavior: ActivityBehavior{
				Name:         "BehaviorActivity",
				MinLatency:   time.Minute,
				MaxLatency:   time.Minute,
				FailureRate:  0.5,
				CustomErrors: []error{errors.New("processor unavailable")},
			},
		},
		{
			name: "probabilistic timeout without static success fallback",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				MinLatency:  time.Minute,
				MaxLatency:  time.Minute,
				TimeoutRate: 0.5,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := DefaultConfig()
			config.Seed = 123

			sim, err := NewWithConfig(config)
			require.NoError(t, err)

			err = sim.RegisterActivityWithBehavior(behaviorActivity, tt.behavior)
			require.Error(t, err)
			require.Contains(t, err.Error(), "virtual activity latency for BehaviorActivity requires modeled behavior")
		})
	}
}

func TestRegisterActivityWithBehaviorAllowsLatencyWithGuaranteedModeledOutcome(t *testing.T) {
	tests := []struct {
		name     string
		behavior ActivityBehavior
	}{
		{
			name: "return value",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  time.Minute,
				MaxLatency:  time.Minute,
			},
		},
		{
			name: "error only",
			behavior: ActivityBehavior{
				Name:       "BehaviorActivity",
				ErrorOnly:  true,
				MinLatency: time.Minute,
				MaxLatency: time.Minute,
			},
		},
		{
			name: "guaranteed failure",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				FailureRate: 1,
				MinLatency:  time.Minute,
				MaxLatency:  time.Minute,
			},
		},
		{
			name: "guaranteed timeout",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				TimeoutRate: 1,
				MinLatency:  time.Minute,
				MaxLatency:  time.Minute,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := DefaultConfig()
			config.Seed = 123

			sim, err := NewWithConfig(config)
			require.NoError(t, err)

			err = sim.RegisterActivityWithBehavior(behaviorActivity, tt.behavior)
			require.NoError(t, err)
		})
	}
}

func TestRegisterActivityWithBehaviorRejectsLatencyWithShouldPanic(t *testing.T) {
	config := DefaultConfig()
	config.Seed = 123

	sim, err := NewWithConfig(config)
	require.NoError(t, err)

	err = sim.RegisterActivityWithBehavior(behaviorActivity, ActivityBehavior{
		Name:        "BehaviorActivity",
		MinLatency:  time.Minute,
		MaxLatency:  time.Minute,
		ShouldPanic: true,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "virtual activity latency for BehaviorActivity does not support ShouldPanic")
}

func TestRegisterActivityWithBehaviorRejectsInvalidLatencyRanges(t *testing.T) {
	tests := []struct {
		name     string
		behavior ActivityBehavior
		wantErr  string
	}{
		{
			name: "negative min latency",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  -time.Second,
			},
			wantErr: "activity latency must be non-negative",
		},
		{
			name: "negative max latency",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MaxLatency:  -time.Second,
			},
			wantErr: "activity latency must be non-negative",
		},
		{
			name: "min greater than max",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  2 * time.Minute,
				MaxLatency:  time.Minute,
			},
			wantErr: "minimum activity latency",
		},
		{
			name: "min greater than zero max",
			behavior: ActivityBehavior{
				Name:        "BehaviorActivity",
				ReturnValue: "approved",
				MinLatency:  time.Minute,
				MaxLatency:  0,
			},
			wantErr: "minimum activity latency",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := DefaultConfig()
			config.Seed = 123

			sim, err := NewWithConfig(config)
			require.NoError(t, err)

			err = sim.RegisterActivityWithBehavior(behaviorActivity, tt.behavior)
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.wantErr)
		})
	}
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
