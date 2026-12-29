package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPayments(t *testing.T) {
	team := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer team.Close()
	for _, tc := range []struct {
		token string
		want  int
	}{{"fixture", 204}, {"wrong", 403}, {"", 503}} {
		rec := httptest.NewRecorder()
		app := payments{team.Client(), team.URL, tc.token}
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/health/payments", nil))
		if rec.Code != tc.want || rec.Body.Len() != 0 {
			t.Errorf("response %d, want %d", rec.Code, tc.want)
		}
	}
}
