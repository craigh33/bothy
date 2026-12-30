// Package mongodb pairs a local replica set's retained volume and credentials.
package mongodb

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	claimName  = "mongodb-data"
	ownerLabel = "bothy.dev/workspace"
	claimLabel = "bothy.dev/claim"
	mismatch   = "MongoDB data and credentials do not match, restore the original claim and Secrets or use a new environment"
)

// Provision creates a new set only in an empty workspace. Never recreate a
// missing claim, rotate a key or adopt another deployment's credentials.
func Provision(t *cluster.Target) error {
	if t.Backend == cluster.Existing || t.Owner == "" || t.Namespace != "bothy-"+t.Owner {
		return errors.New("MongoDB requires a Bothy-managed local workspace")
	}
	const pvc = `jsonpath={.metadata.uid}:{.metadata.labels.bothy\.dev/workspace}:{.status.phase}:{.metadata.deletionTimestamp}`
	claim, err := t.Commands.Output(t.Kube("get", "pvc", claimName, "--ignore-not-found", "-o", pvc))
	if err != nil {
		return fmt.Errorf("check MongoDB storage: %w", err)
	}
	uid, rest, _ := strings.Cut(claim, ":")
	if claim != "" && (uid == "" || rest != t.Owner+":Bound:") {
		return errors.New("mongodb-data must be a bound, healthy claim owned by this workspace")
	}
	const metadata = `jsonpath={.metadata.uid}:{.metadata.labels.bothy\.dev/claim}:{.immutable}:{.metadata.deletionTimestamp}`
	for _, name := range []string{config.MongoSecretName, config.MongoAdminSecret} {
		raw, err := t.Commands.Output(t.Kube("get", "secret", name, "--ignore-not-found", "-o", metadata))
		if err != nil {
			return fmt.Errorf("check MongoDB credentials: %w", err)
		}
		if claim == "" && raw == "" {
			continue
		}
		id, binding, _ := strings.Cut(raw, ":")
		if uid == "" || id == "" || binding != uid+":true:" {
			return errors.New(mismatch)
		}
	}
	if claim != "" {
		return nil
	}
	return initialize(t)
}

type object = map[string]any

func create(t *cluster.Target, resource object, output string) (string, error) {
	data, err := json.Marshal(resource)
	if err != nil {
		return "", err
	}
	cmd := t.Kube("create", "-f", "-", "-o", output)
	cmd.Stdin = bytes.NewReader(data)
	return t.Commands.Output(cmd)
}

func initialize(t *cluster.Target) error {
	uid, err := create(t, object{
		"apiVersion": "v1", "kind": "PersistentVolumeClaim",
		"metadata": object{"name": claimName, "labels": object{ownerLabel: t.Owner}},
		"spec": object{
			"accessModes": []string{"ReadWriteOnce"}, "storageClassName": "standard",
			"resources": object{"requests": object{"storage": "5Gi"}},
		},
	}, "jsonpath={.metadata.uid}")
	if err != nil {
		return fmt.Errorf("create MongoDB storage: %w", err)
	}
	if uid == "" {
		return errors.New("missing MongoDB claim UID")
	}
	password := rand.Text()
	secrets := map[string]object{
		config.MongoAdminSecret: {"root": rand.Text(), "keyfile": rand.Text() + rand.Text()},
		config.MongoSecretName: {
			"password":      password,
			config.MongoURI: "mongodb://bothy:" + password + "@mongodb:27017/app?replicaSet=bothy&authSource=app",
		},
	}
	for name, fields := range secrets {
		_, err := create(t, object{
			"apiVersion": "v1", "kind": "Secret", "immutable": true,
			"metadata":   object{"name": name, "labels": object{claimLabel: uid, ownerLabel: t.Owner}},
			"stringData": fields,
		}, "name")
		// kubectl diagnostics for a rejected object can include stringData.
		if err != nil {
			return fmt.Errorf("could not create %s, check Secret permissions and retained MongoDB storage", name)
		}
	}
	return nil
}
