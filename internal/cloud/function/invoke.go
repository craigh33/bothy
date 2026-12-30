// Package function replays explicit JSON fixtures against local container handlers.
package function

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

const (
	maxBytes       = 1 << 20
	maxPort        = 65535
	lambda         = "lambda"
	cloudEvent     = "cloudevent"
	invocationPath = "/2015-03-31/functions/function/invocations"
)

// Target describes a container port. Docker chooses the loopback host port.
type Target struct {
	Trigger  *queue.Trigger `json:"trigger,omitempty"`
	Protocol string         `json:"protocol"`
	Port     int            `json:"port"`
	Path     string         `json:"path,omitempty"`
}

var route = regexp.MustCompile("^/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]*$")

func (t Target) Validate() error {
	if t.Trigger != nil {
		if err := t.Trigger.Validate(t.Protocol); err != nil {
			return err
		}
	}
	if t.Port < 1 || t.Port > maxPort {
		return errors.New("specify the function's container port")
	}
	switch t.Protocol {
	case lambda:
		if t.Path != "" {
			return errors.New("the Lambda emulator has a fixed invocation path")
		}
	case "http", cloudEvent:
		if t.Path != "" && !route.MatchString(t.Path) {
			return errors.New("use a local function path such as /orders")
		}
	default:
		return errors.New("choose http, cloudevent or lambda for the function protocol")
	}
	return nil
}

// Result contains only the response to an explicit invocation.
type Result struct {
	Status   int             `json:"status"`
	Response json.RawMessage `json:"response"`
}

// Fixture reads one object relative to the checkout. Never pass decoder errors containing fixture values to the UI.
func (t Target) Fixture(dir, file string) ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	data, err := ReadFixture(dir, file)
	if err != nil {
		return nil, err
	}
	if t.Protocol == cloudEvent && !validEnvelope(data) {
		return nil, errors.New("expected a CloudEvent with specversion 1.0, id, source and type")
	}
	return data, nil
}

// ReadFixture loads a JSON object before any provider-specific wrapping.
func ReadFixture(dir, file string) ([]byte, error) {
	if !filepath.IsLocal(file) {
		return nil, errors.New("use a fixture path inside the checkout")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, errors.New("expected a regular JSON fixture up to 1 MiB")
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, errors.New("cannot open the function fixture")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil, errors.New("cannot read JSON fixture within 1 MiB")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' || !json.Valid(data) {
		return nil, errors.New("expected one JSON object")
	}
	return data, nil
}

func validEnvelope(data []byte) bool {
	var event struct {
		Version string `json:"specversion"`
		ID      string `json:"id"`
		Source  string `json:"source"`
		Type    string `json:"type"`
	}
	return json.Unmarshal(data, &event) == nil && event.Version == "1.0" && strings.TrimSpace(event.ID) != "" &&
		strings.TrimSpace(event.Source) != "" && strings.TrimSpace(event.Type) != ""
}

// Invoke sends a single POST. A connection failure does not tell us whether the handler committed its work.
func (t Target) Invoke(ctx context.Context, localPort int, data []byte) (Result, error) {
	if err := t.Validate(); err != nil {
		return Result{}, err
	}
	if localPort < 1 || localPort > maxPort {
		return Result{}, errors.New("no loopback port for this function")
	}
	path := t.Path
	if t.Protocol == lambda {
		path = invocationPath
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d%s", localPort, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if t.Protocol == cloudEvent {
		req.Header.Set("Content-Type", "application/cloudevents+json")
	}
	client := http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, errors.New("no function response, check the handler before replaying")
	}
	defer resp.Body.Close()
	return readResult(resp)
}

func readResult(resp *http.Response) (Result, error) {
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return Result{}, fmt.Errorf("function returned HTTP %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Amz-Function-Error") != "" || resp.Header.Get("Lambda-Runtime-Function-Error-Type") != "" {
		return Result{}, errors.New("the Lambda handler reported an error")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(body) > maxBytes || len(body) > 0 && !json.Valid(body) {
		return Result{}, errors.New(
			"function responded without a usable JSON result, check the handler before replaying",
		)
	}
	if len(body) == 0 {
		body = nil
	}
	return Result{Status: resp.StatusCode, Response: body}, nil
}
