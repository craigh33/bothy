package infrastructure

import (
	"slices"
	"testing"
)

func TestDiffSubscription(t *testing.T) {
	old := Resource{Type: SNSSubscription, Topic: "orders", Queue: "invoices"}
	next := old
	next.Queue = "receipts"
	history := History{
		Previous: &Binding{Environment: Environment{Resources: map[string]Resource{"delivery": old}}},
		Current:  &Binding{Environment: Environment{Resources: map[string]Resource{"delivery": next}}},
	}
	changes := history.Diff().Changes
	if len(changes) != 1 || changes[0].Action != "change" || !slices.Equal(changes[0].Fields, []string{"queue"}) {
		t.Fatal(changes)
	}
}
