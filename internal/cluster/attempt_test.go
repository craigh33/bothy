package cluster

import (
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

func TestGuardAttempt(t *testing.T) {
	s := Target{
		Backend: Existing, Context: "dev/team", Kubeconfig: "fixture", Owner: "abc", Namespace: "bothy-abc",
		Attempt: (Attempt{ID: "job-1"}).WithClaim(), CheckoutID: "checkout",
	}
	s.Attempt.NamespaceUID = "original"
	ns := namespaceIdentity{}
	ns.Metadata.Name = s.Namespace
	ns.Metadata.UID = s.Attempt.NamespaceUID
	ns.Metadata.Labels = map[string]string{
		ownerLabel:           s.Owner,
		claimLabel:           s.Attempt.Claim,
		attemptLabel:         s.Attempt.ID,
		"bothy.dev/checkout": s.CheckoutID,
	}
	s.Commands = &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if cmd.Args[1] == "config" {
				return teamView, nil
			}
			if cmd.Args[5] != "get" || cmd.Args[6] != "namespace" {
				t.Fatal("executed after replacement", cmd.Args)
			}
			out, err := json.Marshal(ns)
			return string(out), err
		},
		RunFunc: func(cmd *exec.Cmd) error { t.Fatal("executed after replacement", cmd.Args); return nil },
	}
	if err := s.CheckContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.GuardAttempt(); err != nil {
		t.Fatal(err)
	}
	ns.Metadata.UID = "new"
	if err := s.Commands.Run(s.Kube("delete", "job", "-l", s.Selector())); err == nil {
		t.Fatal("stale deletion")
	}
	if _, err := s.Commands.Output(s.Kube("get", "pods")); err == nil {
		t.Fatal("stale observation")
	}
	if err := s.Commands.RunStarted(s.Kube("watch"), func() { t.Fatal("unexpected development session") }); err == nil {
		t.Fatal("development session")
	}
}
