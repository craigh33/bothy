package approval

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

// Request contains only the reviewed, redacted launch and its source identity.
type Request struct {
	Source    Source               `json:"source"`
	Plan      workspace.LaunchPlan `json:"plan"`
	Commands  []string             `json:"commands"`
	Published bool                 `json:"published"`
	StateRoot string               `json:"stateRootDigest"`
}

// Review reports the requested scope and, on mismatch, the last approved scope.
type Review struct {
	CheckoutRoot string   `json:"-"`
	Approved     bool     `json:"approved"`
	Reason       string   `json:"reason,omitempty"`
	Current      Request  `json:"current"`
	Previous     *Request `json:"previous,omitempty"`
}

// Inspect reviews one checkout. Worktree identity remains in the plan for
// presentation but is excluded when comparing otherwise matching worktrees.
func (r Records) Inspect(
	home, environment, namespace string,
	opt config.Options,
	target cluster.Options,
) (Review, error) {
	source, root, err := Identify(opt.File)
	if err != nil {
		return Review{}, err
	}
	home, err = canonicalHome(home)
	if err != nil {
		return Review{}, errors.New("cannot verify workspace state directory")
	}
	if inside(root, r.dir) || inside(root, home) || inside(r.dir, home) {
		return Review{}, errors.New("project approvals and workspace state must live outside the checkout")
	}
	source.Contents, err = contents(root)
	if err != nil {
		return Review{}, err
	}
	opt.ReviewRoot = root
	plan, err := workspace.Preview(home, environment, namespace, opt, target)
	if err != nil {
		return Review{}, err
	}
	plan.Permissions = append(
		plan.Permissions,
		"inspect workspace readiness and ports",
		"restart enabled projects",
		"remove owned workloads on down",
	)
	if slices.Contains(plan.Permissions, "run Helm hooks") {
		plan.Permissions = append(plan.Permissions, "uninstall workspace releases and their chart-managed data on down")
	}
	req := Request{
		Source:    source,
		Plan:      plan,
		Commands:  []string{"up", "wait", "status", "ports", "restart", "down"},
		Published: opt.Published,
		StateRoot: fmt.Sprintf("%x", sha256.Sum256([]byte(home))),
	}
	review, err := r.check(req)
	review.CheckoutRoot = root
	return review, err
}

// Resolve existing ancestors without creating state during a review.
func canonicalHome(home string) (string, error) {
	path := home
	for {
		dir, err := filepath.EvalSymlinks(path)
		if err == nil {
			suffix, err := filepath.Rel(path, home)
			if err != nil {
				return "", err
			}
			return filepath.Join(dir, suffix), nil
		}
		if !errors.Is(err, os.ErrNotExist) || path == filepath.Dir(path) {
			return "", err
		}
		if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("cannot resolve dangling link")
		}
		path = filepath.Dir(path)
	}
}

func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func (r Records) check(req Request) (Review, error) {
	result := Review{Current: req}
	saved, err := r.load(req.Source)
	if err == nil {
		result.Previous = &saved
	} else if !errors.Is(err, os.ErrNotExist) {
		return Review{}, errors.New("cannot verify local approval storage")
	}
	switch eligibility := req.Eligible(); {
	case eligibility != nil:
		result.Reason = eligibility.Error()
	case result.Previous == nil:
		result.Reason = "project has no local approval"
	case req.Source.Revision != saved.Source.Revision:
		result.Reason = "Git revision changed"
	case req.Source != saved.Source:
		result.Reason = "checkout contents changed"
	case !req.matches(saved):
		result.Reason = "target, settings or permissions changed"
	default:
		result.Approved = true
		result.Previous = nil
	}
	return result, nil
}

// Eligible restricts agent approvals to a resolved local target.
func (req Request) Eligible() error {
	if req.Plan.Runtime != "kind" && req.Plan.Runtime != "apple" {
		return errors.New("select a managed local runtime with --runtime kind or --runtime apple")
	}
	if len(req.Plan.Blockers) != 0 {
		return errors.New("resolve plan blockers first")
	}
	return nil
}

func (req Request) matches(saved Request) bool {
	req.Plan.ID, req.Plan.Namespace = "", ""
	saved.Plan.ID, saved.Plan.Namespace = "", ""
	current, currentErr := req.LaunchID()
	previous, previousErr := saved.LaunchID()
	return currentErr == nil && previousErr == nil && current == previous
}

// LaunchID binds later operations to the approved request and its specific
// workspace. Tool installation and saving the target do not change the grant.
func (req Request) LaunchID() (string, error) {
	req.Plan.SavedTarget = false
	req.Plan.MissingTools = nil
	data, err := json.Marshal(req)
	if err != nil {
		return "", errors.New("cannot identify reviewed launch")
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// Describe renders the decision for a developer without shell commands or raw YAML.
func (req Request) Describe() string {
	plan := req.Plan
	return fmt.Sprintf(
		"Repository %q at %s\nConfig %q · contents %s\nTarget %q / %q / %q (%q)\nCommands %s\nActions %q\nPermissions %q",
		req.Source.Repository,
		req.Source.Revision,
		req.Source.Config,
		req.Source.Contents,
		plan.Runtime,
		plan.Cluster,
		plan.Namespace,
		plan.Environment,
		strings.Join(req.Commands, ", "),
		plan.Actions,
		plan.Permissions,
	)
}

// Recheck rejects revocation, changes to a running request and worktree drift.
func (req Request) Recheck(next Review) error {
	if !next.Approved {
		return errors.New("approval required: " + next.Reason + ", run bothy trust status")
	}
	if req.Plan.ID != next.Current.Plan.ID || req.Plan.Namespace != next.Current.Plan.Namespace ||
		!req.matches(next.Current) {
		return errors.New("launch request changed during execution, run bothy trust status")
	}
	return nil
}
