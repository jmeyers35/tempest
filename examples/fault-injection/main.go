package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/jmeyers35/tempest/pkg/simulator"
)

func main() {
	// Configure the simulator with fault injection
	config := simulator.DefaultConfig()
	config.Seed = 42 // Fixed seed for reproducible testing
	config.TickIncrement = 1 * time.Minute
	config.MaxTicks = 200 // Allow more ticks for fault scenarios
	config.EnableEventJitter = true

	sim, err := simulator.NewWithConfig(config)
	if err != nil {
		fmt.Printf("Failed to create simulator: %v\n", err)
		return
	}
	fmt.Printf("🚀 Fault Injection Demo - Seed: %d\n", sim.GetSeed())

	// Create workflow for fault injection testing
	wf := &PaymentWorkflow{}
	activities := &PaymentActivities{}

	sim.RegisterWorkflow(wf.ProcessPayment)

	// Register activities through Tempest's explicit behavior API. This uses
	// Temporal's upstream TestWorkflowEnvironment activity mock seam, so it is
	// compatible with the stock SDK and does not require fork-only internals.
	mustRegister := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	mustRegister(sim.RegisterActivityWithBehavior(activities.ValidateCustomer, simulator.ActivityBehavior{
		Name:        "ValidateCustomer",
		ReturnValue: true,
		MinLatency:  25 * time.Millisecond,
		MaxLatency:  75 * time.Millisecond,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ReserveFunds, simulator.ActivityBehavior{
		Name:        "ReserveFunds",
		ReturnValue: "reservation_12345",
		MinLatency:  50 * time.Millisecond,
		MaxLatency:  150 * time.Millisecond,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ProcessCharge, simulator.ActivityBehavior{
		Name:         "ProcessCharge",
		ReturnValue:  "charge_12345",
		MinLatency:   100 * time.Millisecond,
		MaxLatency:   250 * time.Millisecond,
		CustomErrors: []error{errors.New("payment processor unavailable")},
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.ReleaseReservation, simulator.ActivityBehavior{
		Name:      "ReleaseReservation",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.SendCustomerNotification, simulator.ActivityBehavior{
		Name:      "SendCustomerNotification",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.SendMerchantNotification, simulator.ActivityBehavior{
		Name:      "SendMerchantNotification",
		ErrorOnly: true,
	}))
	mustRegister(sim.RegisterActivityWithBehavior(activities.UpdateMerchantAccount, simulator.ActivityBehavior{
		Name:        "UpdateMerchantAccount",
		ReturnValue: true,
	}))

	// Add multiple invariants
	sim.RegisterInvariant(wf.ProcessPayment, simulator.Invariant{
		Name: "payment status is valid",
		Check: func() bool {
			validStatuses := []string{"pending", "completed", "failed", "validation_failed", "charge_failed"}
			for _, status := range validStatuses {
				if wf.State.PaymentStatus == status {
					return true
				}
			}
			return wf.State.PaymentStatus == "" // Initial state
		},
	})

	// Manually inject a fault for a named activity. Because ProcessCharge was
	// registered with RegisterActivityWithBehavior, the workflow will observe this
	// error when it schedules that activity.
	sim.InjectActivityFault("ProcessCharge", errors.New("bank API temporarily unavailable"))
	sim.InjectNetworkDelay("database_connection", 2*time.Second)

	fmt.Println("🎯 Starting simulation with fault injection...")
	err = sim.Run(wf.ProcessPayment)

	// Print comprehensive results
	fmt.Println("\n📊 Simulation Results:")
	fmt.Printf("  Error: %v\n", err)
	fmt.Printf("  Payment Status: %s\n", wf.State.PaymentStatus)
	fmt.Printf("  Random calls made: %d\n", sim.GetRandomCallCount())
	fmt.Printf("  Events processed: %d\n", len(sim.GetEventHistory()))
	fmt.Printf("  Faults injected: %d\n", len(sim.GetFaultHistory()))
	fmt.Printf("  Activity calls observed: %d\n", len(sim.GetActivityCalls()))

	// Print activity call history
	if len(sim.GetActivityCalls()) > 0 {
		fmt.Println("\n🎬 Activity Calls:")
		for i, call := range sim.GetActivityCalls() {
			status := "success"
			if call.Error != nil {
				status = fmt.Sprintf("failed: %v", call.Error)
			}
			fmt.Printf("  %d. %s %s (simulated latency: %v)\n", i+1, call.Name, status, call.Latency)
		}
	}

	// Print fault history
	if len(sim.GetFaultHistory()) > 0 {
		fmt.Println("\n💥 Fault History:")
		for i, fault := range sim.GetFaultHistory() {
			fmt.Printf("  %d. [Tick %d] %s on %s: %s\n",
				i+1, fault.Tick, fault.Type.String(), fault.Target, fault.Details)
		}
	}

	// Print recent events
	fmt.Println("\n📋 Recent Events:")
	events := sim.GetEventHistory()
	start := len(events) - 5
	if start < 0 {
		start = 0
	}
	for i := start; i < len(events); i++ {
		event := events[i]
		fmt.Printf("  [%d] %s: %s\n",
			event.Tick, event.Type.String(), event.Details)
	}
}
