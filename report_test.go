package tempest

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFormatFailureReportIncludesReproductionDetails(t *testing.T) {
	report := formatFailureReport(RunResult{
		ScenarioName:  "payment campaign",
		RunIndex:      37,
		BaseSeed:      12345,
		Seed:          987654,
		WorkflowName:  "PaymentWorkflow",
		Args:          []any{paymentRequest{Amount: 100}},
		WorkflowError: errors.New("workflow failed"),
		Trace: Trace{
			ActivityCalls: []ActivityCall{{Name: "ProcessPayment", Args: []any{100}, Latency: 122 * time.Millisecond, Error: errors.New("processor unavailable")}},
			Faults:        []FaultRecord{{Tick: 3, Type: FaultType(1), Target: "ProcessPayment", Details: "processor unavailable"}},
			Events:        []EventRecord{{Tick: 1, Type: EventType(0), Details: "Tick 1 processed"}},
		},
	}, errors.New("property failed"))

	require.Contains(t, report, "scenario \"payment campaign\" failed")
	require.Contains(t, report, "run index: 37")
	require.Contains(t, report, "base seed: 12345")
	require.Contains(t, report, "run seed: 987654")
	require.NotContains(t, report, "\nseed:")
	require.Contains(t, report, "workflow: PaymentWorkflow")
	require.Contains(t, report, "args: [{100}]")
	require.Contains(t, report, "error: property failed")
	require.Contains(t, report, "workflow error: workflow failed")
	require.Contains(t, report, "activity calls:")
	require.Contains(t, report, "ProcessPayment")
	require.Contains(t, report, "fault history:")
	require.Contains(t, report, "processor unavailable")
	require.Contains(t, report, "recent events:")
}
