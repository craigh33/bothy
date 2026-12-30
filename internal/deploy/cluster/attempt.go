package cluster

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
)

// Attempt separates the CI job's public identifier from the unique claim
// created for this launch and the immutable UID returned by Kubernetes.
type Attempt struct {
	ID           string `json:"id"`
	Claim        string `json:"claim"`
	NamespaceUID string `json:"namespaceUID"`
}

const (
	ownerLabel   = "bothy.dev/workspace"
	attemptLabel = "bothy.dev/attempt"
	claimLabel   = "bothy.dev/run"
)

var attemptClaim = regexp.MustCompile(`^[0-9a-f]{32}$`)

var attemptName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,34}[a-z0-9])?$`)

// Environment separates each attempt's workspace and saved switches.
func (a Attempt) Environment() (string, error) {
	if !attemptName.MatchString(a.ID) {
		return "", errors.New("--attempt needs 1-36 lowercase letters, digits or internal hyphens")
	}
	return "ci-" + a.ID, nil
}

// WithClaim makes even accidental reuse of a public job ID distinguishable.
func (a Attempt) WithClaim() Attempt {
	const claimBytes = 16
	var nonce [claimBytes]byte
	rand.Read(nonce[:])
	a.Claim = hex.EncodeToString(nonce[:])
	return a
}

// Valid reports whether a saved claim can be used for an existing cluster.
func (a Attempt) Valid() bool {
	return attemptName.MatchString(a.ID) && attemptClaim.MatchString(a.Claim) &&
		a.NamespaceUID != ""
}

// OwnershipLabels is the workspace resource identity used for apply and cleanup.
func (s *Target) OwnershipLabels() map[string]any {
	labels := map[string]any{ownerLabel: s.Owner}
	if s.Attempt.ID != "" {
		labels[attemptLabel] = s.Attempt.ID
		labels[claimLabel] = s.Attempt.Claim
	}
	return labels
}

// Selector restricts changes to this workspace and, for a runner, its specific claim.
func (s *Target) Selector() string {
	label := ownerLabel + "=" + s.Owner
	if s.Attempt.ID != "" {
		label += "," + attemptLabel + "=" + s.Attempt.ID + "," + claimLabel + "=" + s.Attempt.Claim
	}
	return label
}

type namespaceIdentity struct {
	Metadata struct {
		Name   string            `json:"name"`
		UID    string            `json:"uid"`
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
}

func (s *Target) checkNamespace(data string) (string, error) {
	var ns namespaceIdentity
	if err := json.Unmarshal(
		[]byte(data),
		&ns,
	); err != nil || ns.Metadata.Name != s.Namespace ||
		ns.Metadata.UID == "" {
		return "", errors.New("cannot identify runner namespace")
	}
	if s.CheckoutID == "" || ns.Metadata.Labels["bothy.dev/checkout"] != s.CheckoutID {
		return "", errors.New("runner namespace belongs to another checkout")
	}
	for key, want := range s.OwnershipLabels() {
		if ns.Metadata.Labels[key] != want {
			return "", errors.New("runner namespace belongs to another attempt")
		}
	}
	return ns.Metadata.UID, nil
}

// CreateAttempt claims a new namespace atomically. Never adopt an existing
// namespace, even if another runner has the same public job ID and checkout.
func (s *Target) CreateAttempt() error {
	if s.Backend != Existing || s.ClusterID == "" || s.Owner == "" || s.Namespace != "bothy-"+s.Owner ||
		!attemptName.MatchString(
			s.Attempt.ID,
		) || !attemptClaim.MatchString(s.Attempt.Claim) || s.Attempt.NamespaceUID != "" || s.CheckoutID == "" {
		return errors.New("expected a fresh runner attempt and verified cluster")
	}
	labels := s.OwnershipLabels()
	labels["bothy.dev/checkout"] = s.CheckoutID
	data, err := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": s.Namespace, "labels": labels},
	})
	if err != nil {
		return err
	}
	cmd := s.Kube("create", "-f", "-", "-o", "json")
	cmd.Stdin = bytes.NewReader(data)
	response, err := s.Commands.Output(cmd)
	if err != nil {
		return err
	}
	s.Attempt.NamespaceUID, err = s.checkNamespace(response)
	return err
}

func (s *Target) verifyAttempt() error {
	if s.Backend != Existing || !s.Attempt.Valid() || s.ClusterID == "" {
		return errors.New("missing saved runner claim or namespace UID")
	}
	cmd := s.Kube("get", "namespace", s.Namespace, "-o", "json")
	cmd.Env = append(os.Environ(), "KUBECONFIG="+s.Kubeconfig)
	data, err := s.Commands.Output(cmd)
	if err != nil {
		return err
	}
	uid, err := s.checkNamespace(data)
	if err != nil {
		return err
	}
	if uid != s.Attempt.NamespaceUID {
		return errors.New("runner namespace was replaced")
	}
	return nil
}

// GuardAttempt keeps the original target for verification, avoiding recursive
// command dispatch and refusing writes after a namespace replacement.
func (s *Target) GuardAttempt() error {
	if !s.Attempt.Valid() {
		return errors.New("missing runner identity")
	}
	if err := s.Verify(); err != nil {
		return err
	}
	s.Commands = &attemptRunner{target: *s}
	return nil
}

// CheckAttempt verifies identity for operations outside the command runner,
// including readiness polls and port forwards.
func (s *Target) CheckAttempt() error {
	if guarded, ok := s.Commands.(*attemptRunner); ok {
		if s.Attempt != guarded.target.Attempt || s.CheckoutID != guarded.target.CheckoutID {
			return errors.New("saved runner claim changed")
		}
		return guarded.target.Verify()
	}
	if s.Commands == nil {
		return errors.New("runner verification unavailable")
	}
	return s.Verify()
}

type attemptRunner struct{ target Target }

func (r *attemptRunner) Run(cmd *exec.Cmd) error {
	if err := r.target.Verify(); err != nil {
		return err
	}
	if cmd.Args[0] == "skaffold" {
		attempt, err := json.Marshal(r.target.Attempt)
		if err != nil {
			return err
		}
		cmd.Env = append(cmd.Environ(), "BOTHY_RUNNER="+string(attempt), "BOTHY_RUNNER_CHECKOUT="+r.target.CheckoutID)
	}
	return r.target.Commands.Run(cmd)
}

func (r *attemptRunner) Output(cmd *exec.Cmd) (string, error) {
	if err := r.target.Verify(); err != nil {
		return "", err
	}
	return r.target.Commands.Output(cmd)
}

func (*attemptRunner) RunStarted(_ *exec.Cmd, _ func()) error {
	return errors.New("runner attempts do not support development sessions")
}
