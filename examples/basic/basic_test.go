package main

import (
	"fmt"
	"testing"

	"github.com/jmeyers35/tempest"
)

func TestLongBankTransactionScenario(t *testing.T) {
	tempest.NewScenario(t, BankTransactionWorkflow).
		WithName("long bank transaction remains valid").
		WithSeed(12141997).
		WithRuns(10).
		WithArgs(1000.0).
		WithProperty(tempest.ResultProperty[float64]("account balance never goes negative", func(run tempest.TypedRunResult[float64]) error {
			if run.Result < 0 {
				return fmt.Errorf("balance is negative: %.2f", run.Result)
			}
			return nil
		})).
		Run()
}
