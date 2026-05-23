package tempest

import (
	"fmt"
	"strings"
)

const maxRecentEvents = 10

func formatFailureReport(run RunResult, err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "scenario %q failed\n", run.ScenarioName)
	fmt.Fprintf(&b, "run index: %d\n", run.RunIndex)
	fmt.Fprintf(&b, "base seed: %d\n", run.BaseSeed)
	fmt.Fprintf(&b, "run seed: %d\n", run.Seed)
	fmt.Fprintf(&b, "workflow: %s\n", run.WorkflowName)
	fmt.Fprintf(&b, "args: %v\n", run.Args)
	fmt.Fprintf(&b, "error: %v\n", err)
	fmt.Fprintf(&b, "\nworkflow error: %v\n", run.WorkflowError)

	if len(run.Trace.ActivityCalls) > 0 {
		b.WriteString("\nactivity calls:\n")
		for i, call := range run.Trace.ActivityCalls {
			fmt.Fprintf(&b, "  %d. %s args=%v latency=%v result=%v error=%v\n", i+1, call.Name, call.Args, call.Latency, call.Result, call.Error)
		}
	}

	if len(run.Trace.Faults) > 0 {
		b.WriteString("\nfault history:\n")
		for i, fault := range run.Trace.Faults {
			fmt.Fprintf(&b, "  %d. tick=%d type=%s target=%s details=%q\n", i+1, fault.Tick, fault.Type.String(), fault.Target, fault.Details)
		}
	}

	events := run.Trace.Events
	if len(events) > maxRecentEvents {
		events = events[len(events)-maxRecentEvents:]
	}
	if len(events) > 0 {
		b.WriteString("\nrecent events:\n")
		for i, event := range events {
			fmt.Fprintf(&b, "  %d. tick=%d %s %s\n", i+1, event.Tick, event.Type.String(), event.Details)
		}
	}

	return b.String()
}
