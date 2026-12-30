package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/project/infrastructure"
)

// Inventory identifies the reviewed source and local ownership without resource values.
type Inventory struct {
	Source      infrastructure.Source `json:"source"`
	Environment string                `json:"environment"`
	Resources   map[string]string     `json:"resources"`
}

var ErrInfrastructure = errors.New("check infrastructure settings and review bothy infra import FILE")

func (c *Config) loadInfrastructure(o Options) error {
	if c.Infrastructure == nil || c.Imported != nil {
		return nil
	}
	if o.Checkout {
		return errors.New("infrastructure imports require a project checkout")
	}
	history, _, err := infrastructure.Load(o.File)
	if err != nil {
		return err
	}
	if history.Current == nil || !maps.Equal(history.Current.Mappings, c.Infrastructure.Resources) {
		return errors.New("missing or out-of-date infrastructure bindings")
	}
	if err = c.Infrastructure.Check(c.Name, &history.Current.Environment); err != nil {
		return err
	}
	return c.bind(&history.Current.Environment)
}

func (c *Config) bind(e *infrastructure.Environment) error {
	c.Imported = &Inventory{Source: e.Source, Environment: e.Environment, Resources: map[string]string{}}
	for _, key := range slices.Sorted(maps.Keys(e.Resources)) {
		m, r := c.Infrastructure.Resources[key], e.Resources[key]
		c.Imported.Resources[key] = m.Mode
		switch m.Mode {
		case infrastructure.Local:
			if m.Variable != "" || m.Project != "" || !c.localResource(key, m.Name, e) {
				return fmt.Errorf("invalid or duplicate local resource %s", key)
			}
		case infrastructure.Project:
			if (r.Type != infrastructure.Function && r.Type != httpsScheme) || c.Projects[m.Project] == nil ||
				m.Variable != "" ||
				m.Name != "" {
				return fmt.Errorf("choose an existing fixture or worker project for %s", key)
			}
		case infrastructure.Linked:
			if err := c.linkResource(key, m, r); err != nil {
				return err
			}
		case infrastructure.Omit:
			if m != (infrastructure.Mapping{Mode: infrastructure.Omit}) {
				return errors.New("omit cannot include target settings")
			}
		default:
			return fmt.Errorf("select local, linked, project or omit for %s", key)
		}
	}
	return nil
}

func (c *Config) localResource(key, name string, e *infrastructure.Environment) bool {
	r := e.Resources[key]
	if emulator := cloudService(r.Type); emulator != "" {
		return c.bindCloud(emulator, cmp.Or(name, key), r, e)
	}
	if r.Type == infrastructure.Database {
		if name == "" {
			name = key
		}
		addon := c.Addons[Postgres]
		if !Name.MatchString(name) || slices.Contains(c.Databases, name) || slices.Contains(addon.Databases, name) {
			return false
		}
		if addon.Databases != nil {
			addon.Databases = append(addon.Databases, name)
			c.Addons[Postgres] = addon
		} else {
			c.Databases = append(c.Databases, name)
		}
		return true
	}
	return c.bindAWS(key, name, e)
}

func (c *Config) bindAWS(key, name string, e *infrastructure.Environment) bool {
	if name != "" && !Name.MatchString(name) {
		return false
	}
	r := e.Resources[key]
	switch r.Type {
	case infrastructure.Queue:
		queue := cmp.Or(name, r.Name)
		if slices.Contains(c.AWS.Queues, queue) {
			return false
		}
		c.AWS.Queues = append(c.AWS.Queues, queue)
	case infrastructure.Bucket:
		if name != "" || slices.Contains(c.AWS.Buckets, r.Name) {
			return false
		}
		c.AWS.Buckets = append(c.AWS.Buckets, r.Name)
	case infrastructure.SNSTopic:
		topic := cmp.Or(name, key)
		if slices.Contains(c.AWS.Topics, topic) {
			return false
		}
		c.AWS.Topics = append(c.AWS.Topics, topic)
	case infrastructure.SNSSubscription:
		topic, queue := c.Infrastructure.Resources[r.Topic], c.Infrastructure.Resources[r.Queue]
		if name != "" || topic.Mode != infrastructure.Local || queue.Mode != infrastructure.Local ||
			e.Resources[r.Topic].Type != infrastructure.SNSTopic || e.Resources[r.Queue].Type != infrastructure.Queue {
			return false
		}
		sub := SNSSubscription{Topic: cmp.Or(topic.Name, r.Topic), Queue: cmp.Or(queue.Name, e.Resources[r.Queue].Name)}
		for _, existing := range c.AWS.Subscriptions {
			if existing.Topic == sub.Topic && existing.Queue == sub.Queue {
				return false
			}
		}
		c.AWS.Subscriptions = append(c.AWS.Subscriptions, sub)
	default:
		return false
	}
	return true
}

func cloudService(kind string) string {
	switch kind {
	case infrastructure.StorageBucket:
		return GCS
	case infrastructure.Topic, infrastructure.Subscription:
		return PubSub
	case infrastructure.BlobContainer, infrastructure.StorageQueue:
		return Azurite
	default:
		return ""
	}
}

func (c *Config) bindCloud(service, name string, r infrastructure.Resource, e *infrastructure.Environment) bool {
	if c.Addons == nil {
		c.Addons = map[string]Addon{}
	}
	addon := c.Addons[service]
	if addon.Resources == nil {
		addon.Resources = &CloudResources{}
	}
	objects := addon.Resources
	switch r.Type {
	case infrastructure.StorageBucket:
		objects.Buckets = append(objects.Buckets, name)
	case infrastructure.Topic:
		objects.Topics = append(objects.Topics, name)
	case infrastructure.Subscription:
		topic := c.Infrastructure.Resources[r.Topic]
		if topic.Mode != infrastructure.Local || e.Resources[r.Topic].Type != infrastructure.Topic {
			return false
		}
		if _, exists := objects.Subscriptions[name]; exists {
			return false
		}
		if objects.Subscriptions == nil {
			objects.Subscriptions = map[string]string{}
		}
		objects.Subscriptions[name] = cmp.Or(topic.Name, r.Topic)
	case infrastructure.BlobContainer:
		objects.Containers = append(objects.Containers, name)
	case infrastructure.StorageQueue:
		objects.Queues = append(objects.Queues, name)
	default:
		return false
	}
	c.Addons[service] = addon
	return true
}

func (c *Config) linkResource(key string, m infrastructure.Mapping, r infrastructure.Resource) error {
	if _, ok := c.Connections[key]; ok || m.Project != "" || m.Name != "" || !validVariable.MatchString(m.Variable) {
		return fmt.Errorf("provide a unique connection and variable for %s", key)
	}
	if c.Connections == nil {
		c.Connections = map[string]Connection{}
	}
	switch r.Type {
	case httpsScheme:
		c.Connections[key] = Connection{Endpoint: &Endpoint{Variable: m.Variable, URL: r.URL}}
	case infrastructure.Database:
		name, field, ok := strings.Cut(r.SecretRef, "/")
		if !ok {
			return errors.New("linked database requires a Secret reference")
		}
		c.Connections[key] = Connection{Secret: name, Keys: map[string]string{m.Variable: field}}
	default:
		return fmt.Errorf("unsupported linked resource %s", key)
	}
	return nil
}

// ReviewInfrastructure builds and validates the next configuration before any local write.
// An empty export selects the previously reviewed binding.
func ReviewInfrastructure(file, export, apply string) (infrastructure.Review, error) {
	var empty infrastructure.Review
	file, err := filepath.Abs(file)
	if err != nil {
		return empty, err
	}
	cfg, err := Read(file, false)
	if err != nil || cfg.Infrastructure == nil {
		return empty, ErrInfrastructure
	}
	history, doc, err := infrastructure.Load(file)
	if err != nil {
		return empty, err
	}
	next, err := history.Next(cfg.Name, cfg.Infrastructure, export)
	if err != nil {
		return empty, err
	}
	review := next.Diff()
	if err = cfg.bind(&next.Current.Environment); err != nil {
		return empty, err
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s%c%s%c", file, 0, export, 0)
	hash.Write(doc.Bytes())
	data := next.Bytes()
	hash.Write(data)
	hash.Write(cfg.inputDigest[:])
	if err = cfg.Resolve(Options{File: file}); err != nil {
		return empty, errors.New("check infrastructure mappings, service connections and project settings")
	}
	for i := range review.Changes {
		row := &review.Changes[i]
		row.Consumers = cfg.consumers(row.Resource, next.Current.Resources[row.Resource].Type)
	}
	if reflect.DeepEqual(history.Current, next.Current) {
		if apply != "" {
			return empty, errors.New("infrastructure already imported, review again")
		}
		return review, nil
	}
	review.ReviewID = hex.EncodeToString(hash.Sum(nil))
	if apply == "" {
		return review, nil
	}
	if apply != review.ReviewID {
		return empty, errors.New("infrastructure inputs changed, review again")
	}
	if err = doc.Save(data); err != nil {
		return empty, err
	}
	review.Applied = true
	return review, nil
}

func (c *Config) consumers(key, kind string) []string {
	m := c.Infrastructure.Resources[key]
	if m.Mode == infrastructure.Project {
		return []string{m.Project}
	}
	if m.Mode == infrastructure.Omit || m.Mode == "" {
		return nil
	}
	target := key
	if m.Mode == infrastructure.Local {
		target = cmp.Or(cloudService(kind), Ministack)
		if kind == infrastructure.Database {
			target = Postgres
		}
	}
	var names []string
	for _, group := range []map[string]*Project{c.Projects, c.Jobs} {
		for n, p := range group {
			if slices.Contains(p.Connect, target) {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	return names
}
