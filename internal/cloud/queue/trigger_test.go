package queue

import "testing"

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		trigger  Trigger
		protocol string
		valid    bool
	}{
		{Trigger{Provider: SQS, Queue: "orders"}, "lambda", true},
		{Trigger{Provider: PubSub, Subscription: "ship", Topic: "orders"}, "cloudevent", true},
		{Trigger{Provider: Azurite, Queue: "orders"}, "http", true},
		{Trigger{Provider: SQS, Queue: "orders"}, "http", false},
		{Trigger{Provider: SQS, Queue: "orders-poison"}, "lambda", false},
		{Trigger{Provider: PubSub, Topic: "orders"}, "cloudevent", false},
		{Trigger{Provider: PubSub, Topic: "orders", Subscription: "google-test"}, "cloudevent", false},
		{Trigger{Provider: Azurite, Queue: "../invalid"}, "http", false},
		{Trigger{Provider: Azurite, Queue: "orders", Subscription: "sub"}, "http", false},
		{Trigger{Provider: "https://remote.example", Queue: "orders"}, "http", false},
	} {
		if (tc.trigger.Validate(tc.protocol) == nil) != tc.valid {
			t.Error(tc)
		}
	}
}
