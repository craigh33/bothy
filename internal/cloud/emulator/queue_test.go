package emulator

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

func TestSQS(t *testing.T) {
	var deleted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=test/") {
			t.Error("expected local test identity")
		}
		var request map[string]any
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid request")
		}
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		switch r.Header.Get("X-Amz-Target") {
		case "AmazonSQS.GetQueueUrl":
			_, _ = io.WriteString(w, `{"QueueUrl":"http://localhost:4566/000000000000/orders"}`)
		case "AmazonSQS.ReceiveMessage":
			if request["VisibilityTimeout"] != float64(queue.LeaseSeconds) {
				t.Error("missing lease")
			}
			_, _ = io.WriteString(
				w,
				`{"Messages":[{"MessageId":"abc","Body":"{}","ReceiptHandle":"receipt","MD5OfBody":"99914b932bd37a50b983c5e7c90ae93b"}]}`,
			)
		case "AmazonSQS.DeleteMessage":
			deleted.Store(request["ReceiptHandle"] == "receipt")
			_, _ = io.WriteString(w, "{}")
		default:
			t.Error("unexpected operation", r.Header.Get("X-Amz-Target"))
		}
	}))
	defer srv.Close()
	b, err := Queue(queue.Trigger{Provider: queue.SQS, Queue: "orders"}, srv.Listener.Addr().(*net.TCPAddr).Port, nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := b.Pull(t.Context())
	if err != nil || msg.ID != "abc" || !strings.Contains(string(msg.Event), `"eventSource":"aws:sqs"`) {
		t.Fatal(err)
	}
	if err = b.Acknowledge(t.Context(), msg); err != nil || !deleted.Load() {
		t.Fatal("not deleted", err)
	}
}

func TestPubSub(t *testing.T) {
	var lease, acked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case subscription + ":pull":
			_, _ = io.WriteString(
				w,
				`{"receivedMessages":[{"ackId":"receipt","message":{"messageId":"123","data":"e30=","attributes":{"key":"value"}}}]}`,
			)
		case subscription + ":modifyAckDeadline":
			lease.Store(
				strings.Contains(string(data), `"ackDeadlineSeconds":180`) && strings.Contains(string(data), "receipt"),
			)
		case subscription + ":acknowledge":
			acked.Store(strings.Contains(string(data), "receipt"))
		default:
			t.Error("unexpected operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	b, err := Queue(
		queue.Trigger{Provider: queue.PubSub, Topic: "orders", Subscription: "workers"},
		srv.Listener.Addr().(*net.TCPAddr).Port,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := b.Pull(t.Context())
	if err != nil || !lease.Load() || string(msg.Body) != "{}" || acked.Load() {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":"123"`, `"key":"value"`, `"data":"e30="`, "google.cloud.pubsub.topic.v1.messagePublished", subscriptions + "workers"} {
		if !strings.Contains(string(msg.Event), want) {
			t.Error(want)
		}
	}
	if err = b.Acknowledge(t.Context(), msg); err != nil || !acked.Load() {
		t.Fatal("not acknowledged", err)
	}
}

func TestAzureQueue(t *testing.T) {
	var deleted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "SharedKey bothylocal:") {
			t.Error("local account missing")
		}
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(
				w,
				`<QueueMessagesList><QueueMessage><MessageId>id</MessageId><PopReceipt>a+b==</PopReceipt><MessageText>{"id":"A&amp;B"}</MessageText></QueueMessage></QueueMessagesList>`,
			)
		case http.MethodPost:
			data, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(data), "A&amp;B") || r.URL.Path != "/bothylocal/orders-poison/messages" {
				t.Error("invalid poison message")
			}
		case http.MethodDelete:
			deleted.Store(r.URL.Query().Get("popreceipt") == "a+b==" && r.URL.Path == "/bothylocal/orders/messages/id")
		}
	}))
	defer srv.Close()
	trigger := queue.Trigger{Provider: queue.Azurite, Queue: "orders"}
	b, err := Queue(trigger, srv.Listener.Addr().(*net.TCPAddr).Port, []byte("test"))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := b.Pull(t.Context())
	if err != nil || string(msg.Event) != `{"id":"A&B"}` || deleted.Load() {
		t.Fatal(err)
	}
	if err = b.Publish(t.Context(), msg.Body, true); err != nil {
		t.Fatal(err)
	}
	if err = b.Acknowledge(t.Context(), msg); err != nil || !deleted.Load() {
		t.Fatal("failed delete", err)
	}
}

func TestQueueRedirect(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		http.Redirect(w, r, "/PRIVATE", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	b, err := Queue(
		queue.Trigger{Provider: queue.Azurite, Queue: "orders"},
		srv.Listener.Addr().(*net.TCPAddr).Port,
		[]byte("test"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Publish(
		t.Context(),
		[]byte("PRIVATE"),
		false,
	); err == nil || strings.Contains(err.Error(), "PRIVATE") ||
		count.Load() != 1 {
		t.Fatal(err, count.Load())
	}
}
