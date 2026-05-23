package main

import (
	"errors"
	"fmt"
	"strings"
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
		WithProperty(tempest.RunProperty("manual charge fault is observed", func(run tempest.RunResult) error {
			if run.WorkflowError == nil {
				return fmt.Errorf("workflow completed without observing injected ProcessCharge fault")
			}
			if !strings.Contains(run.WorkflowError.Error(), "bank API temporarily unavailable") {
				return fmt.Errorf("workflow error = %q, want injected bank API fault", run.WorkflowError.Error())
			}
			if wf.State.PaymentStatus != "charge_failed" {
				return fmt.Errorf("payment status = %q, want charge_failed", wf.State.PaymentStatus)
			}
			return nil
		})).
		Run()
}
