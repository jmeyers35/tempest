package main

import (
	"time"

	"go.temporal.io/sdk/workflow"
)

func BankTransactionWorkflow(ctx workflow.Context, startingBalance float64) (float64, error) {
	logger := workflow.GetLogger(ctx)
	if err := workflow.Sleep(ctx, time.Hour); err != nil {
		return 0, err
	}
	logger.Info("just slept for an hour")
	return startingBalance - 100, nil
}
