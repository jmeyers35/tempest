package tempest

import "fmt"

func formatFailureReport(run RunResult, err error) string {
	return fmt.Sprintf("scenario %q failed\nrun index: %d\nseed: %d\nworkflow: %s\nargs: %v\nerror: %v",
		run.ScenarioName,
		run.RunIndex,
		run.Seed,
		run.WorkflowName,
		run.Args,
		err,
	)
}
