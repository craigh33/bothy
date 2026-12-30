// Package infrastructure reads curated environment exports offline.
package infrastructure

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	StorageBucket   = "gcp.storage.bucket"
	Topic           = "gcp.pubsub.topic"
	Subscription    = "gcp.pubsub.subscription"
	BlobContainer   = "azure.storage.container"
	StorageQueue    = "azure.storage.queue"
	Database        = "postgres.database"
	Bucket          = "aws.s3.bucket"
	Queue           = "aws.sqs.queue"
	SNSTopic        = "aws.sns.topic"
	SNSSubscription = "aws.sns.subscription"
	Function        = "aws.lambda.function"
	HTTPS           = "https"
	Local           = "local"
	Linked          = "linked"
	Project         = "project"
	Omit            = "omit"
	maxExport       = 1 << 20
)

// Policy belongs to the checkout. An export cannot select its own targets.
type Policy struct {
	Tool        string
	Stack       string
	Environment string
	Revision    string
	Resources   map[string]Mapping
}

type Mapping struct {
	Mode     string `json:"mode,omitempty"`
	Project  string `json:"project,omitempty"`
	Variable string `json:"variable,omitempty"`
	Name     string `json:"name,omitempty"`
}

type Environment struct {
	APIVersion  string              `json:"apiVersion"  yaml:"apiVersion"`
	Kind        string              `json:"kind"`
	Project     string              `json:"project"`
	Environment string              `json:"environment"`
	Source      Source              `json:"source"`
	Resources   map[string]Resource `json:"resources"`
}

type Source struct {
	Tool      string    `json:"tool"`
	Stack     string    `json:"stack"`
	Revision  string    `json:"revision"`
	ExpiresAt time.Time `json:"expiresAt" yaml:"expiresAt"`
}

type Resource struct {
	Type        string `json:"type"`
	Name        string `json:"name,omitempty"`
	Topic       string `json:"topic,omitempty"`
	Queue       string `json:"queue,omitempty"`
	SecretRef   string `json:"secretRef,omitempty"   yaml:"secretRef"`
	ArtifactRef string `json:"artifactRef,omitempty" yaml:"artifactRef"`
	URL         string `json:"url,omitempty"`
}

var (
	identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")
	alias      = regexp.MustCompile("^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$")
	bucket     = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")
	topic      = regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$")
	queue      = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")
	secret     = regexp.MustCompile("^[a-z0-9][a-z0-9.-]{0,252}/[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,252}$")
	ErrExport  = errors.New(
		"expected one curated bothy.dev/v1alpha1 Environment export without state, plans or extra fields",
	)
)

// Read limits the input before decoding. Decoder errors may include secret values.
func Read(file string) (Environment, error) {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxExport {
		return Environment{}, errors.New("choose a regular environment export up to 1 MiB")
	}
	f, err := os.Open(file)
	if err != nil {
		return Environment{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxExport+1))
	if err != nil || len(data) > maxExport {
		return Environment{}, ErrExport
	}
	var env Environment
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if d.Decode(&env) != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		return Environment{}, ErrExport
	}
	env.Source.ExpiresAt = env.Source.ExpiresAt.UTC()
	if err = env.validate(); err != nil {
		return Environment{}, err
	}
	return env, nil
}

func (e *Environment) validate() error {
	if e.APIVersion != "bothy.dev/v1alpha1" || e.Kind != "Environment" || !alias.MatchString(e.Project) ||
		!identifier.MatchString(e.Environment) || !identifier.MatchString(e.Source.Revision) || len(e.Resources) == 0 {
		return ErrExport
	}
	if !slices.Contains([]string{"terraform", "opentofu", "pulumi"}, e.Source.Tool) {
		return ErrExport
	}
	for part := range strings.SplitSeq(e.Source.Stack, "/") {
		if !identifier.MatchString(part) {
			return ErrExport
		}
	}
	for _, key := range slices.Sorted(maps.Keys(e.Resources)) {
		if !alias.MatchString(key) || !e.Resources[key].valid() {
			return ErrExport
		}
	}
	return nil
}

func (r Resource) valid() bool {
	switch r.Type {
	case StorageBucket, Topic, BlobContainer, StorageQueue:
		return r == (Resource{Type: r.Type, Name: r.Name}) && (r.Name == "" || identifier.MatchString(r.Name))
	case Subscription:
		return r == (Resource{Type: r.Type, Name: r.Name, Topic: r.Topic}) &&
			(r.Name == "" || identifier.MatchString(r.Name)) &&
			(r.Topic == "" || alias.MatchString(r.Topic))
	case Database:
		return r == (Resource{Type: Database, SecretRef: r.SecretRef}) &&
			(r.SecretRef == "" || secret.MatchString(r.SecretRef))
	case Bucket:
		return r == (Resource{Type: Bucket, Name: r.Name}) && bucket.MatchString(r.Name)
	case Queue:
		return r == (Resource{Type: Queue, Name: r.Name}) && queue.MatchString(r.Name)
	case SNSTopic:
		return r == (Resource{Type: SNSTopic, Name: r.Name}) && (r.Name == "" || topic.MatchString(r.Name))
	case SNSSubscription:
		if r == (Resource{Type: SNSSubscription}) {
			return true // Previously unsupported subscriptions could be explicitly omitted.
		}
		return r == (Resource{Type: SNSSubscription, Topic: r.Topic, Queue: r.Queue}) &&
			alias.MatchString(r.Topic) && alias.MatchString(r.Queue)
	case Function:
		return r == (Resource{Type: Function, ArtifactRef: r.ArtifactRef}) && identifier.MatchString(r.ArtifactRef)
	case HTTPS:
		return r == (Resource{Type: HTTPS, URL: r.URL}) && validEndpoint(r.URL)
	default:
		return identifier.MatchString(r.Type) && r == (Resource{Type: r.Type})
	}
}

// Check enforces the expected identity on every launch, including after undo.
func (p *Policy) Check(project string, e *Environment) error {
	if p == nil || e == nil {
		return errors.New("configure infrastructure and run bothy infra import FILE before launch")
	}
	if err := e.validate(); err != nil {
		return err
	}
	if project != e.Project || p.Stack != e.Source.Stack || p.Tool != e.Source.Tool || p.Environment != e.Environment {
		return errors.New("infrastructure project, tool, stack or environment does not match")
	}
	if p.Revision != "" && p.Revision != e.Source.Revision {
		return errors.New("unexpected infrastructure revision")
	}
	if !e.Source.ExpiresAt.After(time.Now()) {
		return errors.New("infrastructure export expired or missing expiresAt")
	}
	for _, key := range slices.Sorted(maps.Keys(e.Resources)) {
		if _, ok := p.Resources[key]; !ok {
			return fmt.Errorf("unmapped infrastructure resource %s, choose a mapping or explicitly omit it", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(p.Resources)) {
		if _, ok := e.Resources[key]; !ok && p.Resources[key].Mode != Omit {
			return fmt.Errorf("required infrastructure resource %s is missing", key)
		}
	}
	return nil
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == HTTPS && u.User == nil && u.Hostname() != "" && !strings.ContainsAny(raw, "?#")
}
