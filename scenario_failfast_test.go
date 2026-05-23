package tempest

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScenarioFailFastStopsAfterFirstFailingRun(t *testing.T) {
	if os.Getenv("TEMPEST_FAILFAST_HELPER") == "1" {
		TestScenarioFailFastHelper(t)
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestScenarioFailFastStopsAfterFirstFailingRun")
	cmd.Env = append(os.Environ(), "TEMPEST_FAILFAST_HELPER=1")
	output, err := cmd.CombinedOutput()

	require.Error(t, err)
	text := string(output)
	require.Contains(t, text, "run-000_seed-")
	require.NotContains(t, text, "later run executed after fail-fast")
	require.Contains(t, text, "property \"fails first run\" failed")
}

func TestScenarioFailFastHelper(t *testing.T) {
	if os.Getenv("TEMPEST_FAILFAST_HELPER") != "1" {
		t.Skip("helper test only runs in subprocess")
	}

	NewScenario(t, successfulWorkflow).
		WithSeed(12345).
		WithRuns(3).
		WithArgs(paymentRequest{Amount: 100}).
		WithProperty(RunProperty("fails first run", func(run RunResult) error {
			if run.RunIndex == 0 {
				return errors.New("first run failed")
			}
			return errors.New("later run executed after fail-fast")
		})).
		Run()
}
