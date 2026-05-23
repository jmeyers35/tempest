package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/jmeyers35/tempest"
)

func TestPaymentProcessingScenario(t *testing.T) {
	wf := &PaymentWorkflow{}
	activities := &PaymentActivities{}

	tempest.NewScenario(t, wf.ProcessPayment).
		WithName("payment processing completes").
		WithSeed(99).
		WithRuns(25).
		WithConfig(tempest.SimulatorConfig{
			Seed:          99,
			TickIncrement: time.Minute,
			MaxTicks:      200,
		}).
		WithActivityBehavior(activities.ValidateCustomer, tempest.ActivityBehavior{Name: "ValidateCustomer", ReturnValue: true}).
		WithActivityBehavior(activities.ReserveFunds, tempest.ActivityBehavior{Name: "ReserveFunds", ReturnValue: "reservation_12345"}).
		WithActivityBehavior(activities.ProcessCharge, tempest.ActivityBehavior{Name: "ProcessCharge", ReturnValue: "charge_12345"}).
		WithActivityBehavior(activities.ReleaseReservation, tempest.ActivityBehavior{Name: "ReleaseReservation", ErrorOnly: true}).
		WithActivityBehavior(activities.SendCustomerNotification, tempest.ActivityBehavior{Name: "SendCustomerNotification", ErrorOnly: true}).
		WithActivityBehavior(activities.SendMerchantNotification, tempest.ActivityBehavior{Name: "SendMerchantNotification", ErrorOnly: true}).
		WithActivityBehavior(activities.UpdateMerchantAccount, tempest.ActivityBehavior{Name: "UpdateMerchantAccount", ReturnValue: true}).
		WithProperty(tempest.ResultProperty[*PaymentResult]("successful payment has terminal success result", func(run tempest.TypedRunResult[*PaymentResult]) error {
			if run.Result == nil {
				return fmt.Errorf("payment result was nil")
			}
			if !run.Result.Success {
				return fmt.Errorf("payment did not succeed: %s", run.Result.Message)
			}
			if run.Result.ChargeID == "" {
				return fmt.Errorf("successful payment did not include a charge id")
			}
			if wf.State.PaymentStatus != "completed" {
				return fmt.Errorf("payment status = %q, want completed", wf.State.PaymentStatus)
			}
			return nil
		})).
		Run()
}
