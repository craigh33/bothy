// Command receipts demonstrates how a local handler tolerates event replay.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"time"
)

const pubsubRoute = "/pubsub"

type order struct {
	Fail  bool   `json:"failAfterWrite"`
	ID    string `json:"order"`
	Crash bool   `json:"crashAfterWrite"`
}

var orderID = regexp.MustCompile("^[a-z0-9-]{1,64}$")

func main() {
	for _, dir := range []string{"receipts", "quarantine"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			log.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /orders", receive)
	mux.HandleFunc("POST /queue", receive)
	mux.HandleFunc("POST "+pubsubRoute, receive)
	mux.HandleFunc("POST /events", receive)
	server := http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func receive(w http.ResponseWriter, r *http.Request) {
	const limit = 1 << 20
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	event, err := decodeOrder(r, payload)
	w.Header().Set("Content-Type", "application/json")
	if err != nil || !orderID.MatchString(event.ID) {
		if r.URL.Path == "/queue" || r.URL.Path == pubsubRoute {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		file := fmt.Sprintf("quarantine/%x.json", sha256.Sum256(payload))
		if os.WriteFile(file, payload, 0600) != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"quarantine": file})
		return
	}
	result, err := save(event)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if event.Fail && result["duplicate"] == false {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func save(event order) (map[string]any, error) {
	path := fmt.Sprintf("receipts/%x.json", sha256.Sum256([]byte(event.ID)))
	// Publish only complete receipts, even when both handlers process the same order.
	f, err := os.CreateTemp(".", ".pending-*")
	if err != nil {
		return nil, err
	}
	err = json.NewEncoder(f).Encode(map[string]string{"order": event.ID})
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Link(f.Name(), path)
	}
	_ = os.Remove(f.Name())
	duplicate := errors.Is(err, os.ErrExist)
	if err != nil && !duplicate {
		return nil, err
	}
	if event.Crash && !duplicate {
		// Simulate a crash between commit and acknowledgement.
		os.Exit(1)
	}
	entries, err := os.ReadDir("receipts")
	if err != nil {
		return nil, err
	}
	return map[string]any{"order": event.ID, "receipt": path, "duplicate": duplicate, "count": len(entries)}, nil
}

func decodeOrder(r *http.Request, payload []byte) (order, error) {
	var event order
	if r.URL.Path == "/events" || r.URL.Path == pubsubRoute {
		var envelope struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if r.Header.Get("Content-Type") != "application/cloudevents+json" || json.Unmarshal(payload, &envelope) != nil {
			return event, errors.New("invalid CloudEvent")
		}
		payload = envelope.Data
		if r.URL.Path == pubsubRoute {
			var body struct {
				Message struct {
					Data []byte `json:"data"`
				} `json:"message"`
			}
			if envelope.Type != "google.cloud.pubsub.topic.v1.messagePublished" ||
				json.Unmarshal(payload, &body) != nil {
				return event, errors.New("invalid Pub/Sub envelope")
			}
			payload = body.Message.Data
		}
	}
	err := json.Unmarshal(payload, &event)
	return event, err
}
