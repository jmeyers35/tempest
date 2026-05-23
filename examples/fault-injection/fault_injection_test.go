package main

import (
	"errors"
	"testing"
	"time"

	"github.com/jmeyers35/tempest"
)

func TestPaymentFaultInjectionScenario(t *testing.T) {
	wf := &PaymentWorkflow{}
	activities := &PaymentActivities{}

	tempest.NewScenario(t, wf.ProcessPayment).
		WithName("payment fault injection").
		WithSeed(42).
		WithRuns(25).
		WithConfig(tempest.SimulatorConfig{
			Seed:              42,
			TickIncrement:     time.Minute,
			MaxTicks:          200,
			EnableEventJitter: true,
		}).
		WithActivityBehavior(activities.ValidateCustomer, tempest.ActivityBehavior{Name: "ValidateCustomer", ReturnValue: true, MinLatency: 25 * time.Millisecond, MaxLatency: 75 * time.Millisecond}).
		WithActivityBehavior(activities.ReserveFunds, tempest.ActivityBehavior{Name: "ReserveFunds", ReturnValue: "reservation_12345", MinLatency: 50 * time.Millisecond, MaxLatency: 150 * time.Millisecond}).
		WithActivityBehavior(activities.ProcessCharge, tempest.ActivityBehavior{Name: "ProcessCharge", ReturnValue: "charge_12345", MinLatency: 100 * time.Millisecond, MaxLatency: 250 * time.Millisecond, CustomErrors: []error{errors.New("payment processor unavailable")}}).
		WithActivityBehavior(activities.ReleaseReservation, tempest.ActivityBehavior{Name: "ReleaseReservation", ErrorOnly: true}).
		WithActivityBehavior(activities.SendCustomerNotification, tempest.ActivityBehavior{Name: "SendCustomerNotification", ErrorOnly: true}).
		WithActivityBehavior(activities.SendMerchantNotification, tempest.ActivityBehavior{Name: "SendMerchantNotification", ErrorOnly: true}).
		WithActivityBehavior(activities.UpdateMerchantAccount, tempest.ActivityBehavior{Name: "UpdateMerchantAccount", ReturnValue: true}).
		WithRegister(func(sim *tempest.Simulator) {
			sim.InjectActivityFault("ProcessCharge", errors.New("bank API temporarily unavailable"))
			_ = sim.InjectNetworkDelay("database_connection", 2*time.Second)
		}).
		WithProperty(tempest.RunProperty("payment reaches a known status", func(run tempest.RunResult) error {
			switch wf.State.PaymentStatus {
			case "", "pending", "funds_reserved", "charged", "completed", "failed", "validation_failed", "reservation_failed", "reservation_released", "charge_failed", "settlement_failed":
				return nil
			default:
				return errors.New("payment reached unknown status: " + wf.State.PaymentStatus)
			}
		})).
		Run()
}
