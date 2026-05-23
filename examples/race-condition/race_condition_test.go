package main

import (
	"fmt"
	"testing"

	"github.com/jmeyers35/tempest"
)

func TestOrderBatchScenarioKeepsInventoryNonNegative(t *testing.T) {
	activities := &OrderActivities{}
	batch := &OrderBatchProcessor{}
	orders := []OrderRequest{
		{OrderID: "order-1", ProductID: "laptop", Quantity: 2, Amount: 2000, CustomerID: "customer-1"},
		{OrderID: "order-2", ProductID: "laptop", Quantity: 3, Amount: 3000, CustomerID: "customer-2"},
		{OrderID: "order-3", ProductID: "mouse", Quantity: 5, Amount: 100, CustomerID: "customer-3"},
	}

	tempest.NewScenario(t, batch.ProcessBatchOrders).
		WithName("batch orders preserve inventory").
		WithSeed(2024).
		WithRuns(25).
		WithArgs(orders).
		WithRegister(func(sim *tempest.Simulator) {
			GlobalInventory = &InventorySystem{
				inventory: map[string]int{
					"laptop":   10,
					"mouse":    50,
					"keyboard": 25,
					"monitor":  15,
				},
				reservations: make(map[string]int),
			}
		}).
		WithActivity(activities.CheckInventory).
		WithActivity(activities.ReserveItems).
		WithActivity(activities.ProcessPayment).
		WithActivity(activities.FulfillOrder).
		WithActivity(activities.CancelReservation).
		WithProperty(tempest.RunProperty("inventory never becomes negative", func(run tempest.RunResult) error {
			if run.WorkflowError != nil {
				return run.WorkflowError
			}
			for productID, status := range GlobalInventory.GetStatus() {
				if status.Available < 0 {
					return fmt.Errorf("product %s available inventory is negative: %+v", productID, status)
				}
				if status.Reserved < 0 {
					return fmt.Errorf("product %s reserved inventory is negative: %+v", productID, status)
				}
			}
			return nil
		})).
		Run()
}
