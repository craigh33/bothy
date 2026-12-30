package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestReceive(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"receipts", "quarantine"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"order":"item"}`)),
		httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(`{"data":{"order":"item"}}`)),
	} {
		if request.URL.Path == "/events" {
			request.Header.Set("Content-Type", "application/cloudevents+json")
		}
		wg.Go(func() {
			res := httptest.NewRecorder()
			receive(res, request)
			var receipt struct {
				Count     int  `json:"count"`
				Duplicate bool `json:"duplicate"`
			}
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &receipt) != nil || receipt.Count != 1 {
				t.Error(res.Code, res.Body)
			}
			results <- receipt.Duplicate
		})
	}
	wg.Wait()
	if <-results == <-results {
		t.Error("expected one new receipt and one duplicate")
	}
	entries, err := os.ReadDir("receipts")
	if err != nil || len(entries) != 1 || strings.Contains(entries[0].Name(), "item") {
		t.Fatal(entries, err)
	}
	data, err := os.ReadFile("receipts/" + entries[0].Name())
	if err != nil || strings.TrimSpace(string(data)) != `{"order":"item"}` {
		t.Error(string(data), err)
	}
	res := httptest.NewRecorder()
	receive(res, httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"order":"../item"}`)))
	if res.Code != http.StatusAccepted || !strings.Contains(res.Body.String(), "quarantine/") {
		t.Error(res.Code, res.Body)
	}
}
