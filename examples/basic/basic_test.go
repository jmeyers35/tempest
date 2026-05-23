package main

import (
	"fmt"
	"testing"

	"github.com/jmeyers35/tempest"
)

func TestLongBankTransactionScenario(t *testing.T) {
	wf := &Workflow{Balance: 1000}

	tempest.NewScenario(t, wf.DoALongBankTransaction).
		WithName("long bank transaction remains valid").
		WithSeed(12141997).
		WithRuns(10).
		WithProperty(tempest.RunProperty("account balance never goes negative", func(run tempest.RunResult) error {
			if run.WorkflowError != nil {
				return fmt.Errorf("workflow failed under scenario: %w", run.WorkflowError)
			}
			if wf.Balance < 0 {
				return fmt.Errorf("balance is negative: %.2f", wf.Balance)
			}
			return nil
		})).
		Run()
}
