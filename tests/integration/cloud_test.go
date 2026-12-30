//go:build integration

package integration

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type cloudClient struct {
	client *http.Client
	ports  map[string]string
	key    []byte
}

func (k kindSuite) cloud(t *testing.T) {
	dir := t.TempDir()
	spec, err := os.ReadFile(filepath.Join(k.root, "examples/cloud/bothy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "bothy.yaml"), spec, 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	client := *k.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := cloudClient{client: &client}
	if err = json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &c.ports); err != nil {
		t.Fatal(err)
	}
	// Keep generated credentials out of the command log.
	env, err := exec.Command("kubectl", "-n", k.namespace(t, dir), "exec", "deployment/web", "--", "env").Output()
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{}
	for line := range strings.SplitSeq(string(env), "\n") {
		name, value, _ := strings.Cut(line, "=")
		settings[name] = value
	}
	for item := range strings.SplitSeq(settings["AZURE_STORAGE_CONNECTION_STRING"], ";") {
		name, value, _ := strings.Cut(item, "=")
		settings[name] = value
	}
	for name, want := range map[string]string{
		"STORAGE_EMULATOR_HOST": "http://gcs:4443",
		"PUBSUB_EMULATOR_HOST":  "pubsub:8085",
		"PUBSUB_PROJECT_ID":     "bothy-local",
		"AccountName":           "bothylocal",
		"BlobEndpoint":          "http://azurite:10000/bothylocal",
		"QueueEndpoint":         "http://azurite:10001/bothylocal",
		"TableEndpoint":         "http://azurite:10002/bothylocal",
	} {
		if settings[name] != want {
			t.Fatalf("incorrect %s in web", name)
		}
	}
	c.key, err = base64.StdEncoding.DecodeString(settings["AccountKey"])
	if err != nil || len(c.key) == 0 {
		t.Fatal("invalid Azurite account key")
	}
	t.Run("gcs", c.gcs)
	t.Run("pubsub", c.pubsub)
	t.Run("azurite", c.azurite)
	t.Run("repeat", func(t *testing.T) {
		runKind(t, dir, k.binary, "up")
		if err := json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &c.ports); err != nil {
			t.Fatal(err)
		}
		for service, path := range map[string]string{
			"gcs:4443":      "/storage/v1/b/bothy-cloud/o/proof?alt=media",
			"azurite:10000": "/bothylocal/cloud/proof",
		} {
			if got := c.request(t, service, "GET", path, ""); string(got) != "bothy" {
				t.Fatalf("%s lost its object after a repeated launch", service)
			}
		}
	})
}

func (c cloudClient) gcs(t *testing.T) {
	const service = "gcs:4443"
	c.request(t, service, "POST", "/upload/storage/v1/b/bothy-cloud/o?uploadType=media&name=proof", "bothy")
	if got := c.request(t, service, "GET", "/storage/v1/b/bothy-cloud/o/proof?alt=media", ""); string(got) != "bothy" {
		t.Fatalf("unexpected GCS object %q", got)
	}
}

func (c cloudClient) pubsub(t *testing.T) {
	const service = "pubsub:8085"
	const topic = "/v1/projects/bothy-local/topics/orders"
	const sub = "/v1/projects/bothy-local/subscriptions/worker"
	c.request(t, service, "POST", topic+":publish", `{"messages":[{"data":"Ym90aHk="}]}`)
	data := c.request(t, service, "POST", sub+":pull", `{"maxMessages":1}`)
	var pull struct {
		Messages []struct {
			Message struct {
				Data []byte `json:"data"`
			} `json:"message"`
		} `json:"receivedMessages"`
	}
	if err := json.Unmarshal(
		data,
		&pull,
	); err != nil || len(pull.Messages) != 1 ||
		string(pull.Messages[0].Message.Data) != "bothy" {
		t.Fatalf("unexpected Pub/Sub response %s", data)
	}
}

func (c cloudClient) azurite(t *testing.T) {
	const service = "azurite:10000"
	const blob = "/bothylocal/cloud/proof"
	c.request(t, service, "PUT", blob, "bothy")
	if got := c.request(t, service, "GET", blob, ""); string(got) != "bothy" {
		t.Fatalf("unexpected Azure blob %q", got)
	}
	c.request(t, "azurite:10001", "GET", "/bothylocal/proof?comp=metadata", "")
	c.request(t, "azurite:10002", "GET", "/bothylocal/Tables", "")
}

func (c cloudClient) request(t *testing.T, service, method, path, body string) []byte {
	t.Helper()
	address := c.ports[service]
	if !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatalf("missing local forward for %s", service)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+address+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case strings.HasPrefix(service, "azurite:"):
		c.authorize(req, service)
	case strings.HasPrefix(path, "/upload/"):
		req.Header.Set("Content-Type", "application/octet-stream")
	default:
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		t.Fatalf("%s %s %s: %s", service, method, path, resp.Status)
	}
	return data
}

// Azurite's path-style Shared Key signatures include the account twice.
func (c cloudClient) authorize(req *http.Request, service string) {
	const version = "2021-12-02"
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("X-Ms-Date", date)
	req.Header.Set("X-Ms-Version", version)
	resource := "/bothylocal" + req.URL.Path
	signature := []string{req.Method, "", "", date, resource}
	if service == "azurite:10002" {
		req.Header.Set("Accept", "application/json;odata=nometadata")
	} else {
		headers := [12]string{req.Method}
		signature = headers[:]
		if req.ContentLength > 0 {
			signature[3] = strconv.FormatInt(req.ContentLength, 10)
			req.Header.Set("X-Ms-Blob-Type", "BlockBlob")
			signature = append(signature, "x-ms-blob-type:BlockBlob")
		}
		if req.URL.Query().Get("comp") == "metadata" {
			resource += "\ncomp:metadata"
		}
		signature = append(signature, "x-ms-date:"+date, "x-ms-version:"+version, resource)
	}
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte(strings.Join(signature, "\n")))
	req.Header.Set("Authorization", "SharedKey bothylocal:"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}
