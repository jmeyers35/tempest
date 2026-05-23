package tempest

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunPropertyExecutesCheck(t *testing.T) {
	called := false
	property := RunProperty("records behavior", func(run RunResult) error {
		called = true
		require.Equal(t, "payment", run.ScenarioName)
		return nil
	})

	err := property.Check(RunResult{ScenarioName: "payment"})

	require.NoError(t, err)
	require.True(t, called)
	require.Equal(t, "records behavior", property.Name())
}

func TestRunPropertyRejectsEmptyName(t *testing.T) {
	require.Panics(t, func() {
		RunProperty("", func(RunResult) error { return nil })
	})
}

func TestRunPropertyRejectsNilCheck(t *testing.T) {
	require.Panics(t, func() {
		RunProperty("records behavior", nil)
	})
}

func TestResultPropertyFailsClosedOnWorkflowError(t *testing.T) {
	property := ResultProperty[string]("result is ok", func(run TypedRunResult[string]) error {
		return nil
	})

	err := property.Check(RunResult{WorkflowError: errors.New("workflow failed")})

	require.Error(t, err)
	require.Contains(t, err.Error(), "workflow failed")
}

func TestResultPropertyDecodesWorkflowResult(t *testing.T) {
	property := ResultProperty[string]("result is ok", func(run TypedRunResult[string]) error {
		require.Equal(t, "approved", run.Result)
		return nil
	})

	run := RunResult{
		workflowResult: func(valuePtr any) error {
			target := valuePtr.(*string)
			*target = "approved"
			return nil
		},
	}

	require.NoError(t, property.Check(run))
}

func TestWorkflowResultRequiresGetter(t *testing.T) {
	var result string

	err := (RunResult{}).WorkflowResult(&result)

	require.Error(t, err)
	require.Contains(t, err.Error(), "workflow result is unavailable")
}
