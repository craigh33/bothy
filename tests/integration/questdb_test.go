//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComposeQuestDB(t *testing.T) {
	if os.Getenv("BOTHY_TEST_COMPOSE") != "1" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Docker runner")
	}
	bin := filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")
	t.Setenv("BOTHY_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/questdb")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runKind(t, dir, bin, "down") })
	for attempt := range 2 {
		if attempt != 0 {
			runKind(t, dir, bin, "down")
		}
		start := time.Now()
		runKind(t, dir, bin, "up")
		var ports map[string]string
		if err := json.Unmarshal([]byte(runKind(t, dir, bin, "ports", "--json")), &ports); err != nil {
			t.Fatal(err)
		}
		address := ports["questdb:9000"]
		if !strings.HasPrefix(address, "127.0.0.1:") {
			t.Fatal("missing loopback binding")
		}
		endpoint := "http://" + address + "/api/v1/sql/execute"
		if attempt == 0 {
			for range 2 {
				questSQL(t, dir, endpoint, "seed.sql")
			}
		}
		rows := questSQL(t, dir, endpoint, "latency.sql")
		rows.check(t)
		t.Logf("Launch %d to verified SQL results: %v", attempt+1, time.Since(start))
	}
}

func questSQL(t *testing.T, dir, endpoint, file string) minuteBuckets {
	t.Helper()
	query, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	client := http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?query="+url.QueryEscape(string(query)), nil)
	if err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		resp, err := client.Do(req)
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		var body struct {
			Dataset [][]any `json:"dataset"`
			Error   string  `json:"error"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || decodeErr != nil || body.Error != "" {
			t.Fatalf("%s returned %s: %s (%v)", file, resp.Status, body.Error, decodeErr)
		}
		if file == "latency.sql" && body.Dataset == nil {
			t.Fatal("the QuestDB SQL response omitted dataset")
		}
		return body.Dataset
	}
	t.Fatalf("waiting for QuestDB: %v", ctx.Err())
	return nil
}

type minuteBuckets [][]any

func (rows minuteBuckets) check(t *testing.T) {
	t.Helper()
	if len(rows) != 2 {
		t.Fatal("expected two order latency buckets", rows)
	}
	for i, mean := range []float64{20, 50} {
		row := rows[i]
		if len(row) != 3 || row[1] != float64(3) || row[2] != mean {
			t.Fatal("unexpected latency bucket", row)
		}
		stamp, ok := row[0].(string)
		if !ok || !strings.HasPrefix(stamp, fmt.Sprintf("2026-01-01T00:%02d:00", i)) {
			t.Fatal("unexpected minute", stamp)
		}
	}
}
