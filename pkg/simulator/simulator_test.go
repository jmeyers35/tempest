package simulator

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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

func TestTemporalSDKResolvesToUpstreamModule(t *testing.T) {
	cmd := exec.Command("go", "list", "-m", "go.temporal.io/sdk")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))

	resolved := strings.TrimSpace(string(output))
	require.Contains(t, resolved, "go.temporal.io/sdk v")
	require.NotContains(t, resolved, "=> ./sdk-go")
}
