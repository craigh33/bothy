// Package previewbroker connects interactive clients to a platform-managed socket.
// The project cannot choose the socket, target, access policy or lifetime.
package previewbroker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

const (
	socket     = "/var/run/bothy/preview.sock"
	MaxMessage = 16 << 10
	// WorkTimeout leaves room for three Gateway API calls and policy checks.
	WorkTimeout   = 20 * time.Second
	responseGrace = 5 * time.Second
)

var (
	ErrDenied  = errors.New("preview unavailable or permission denied")
	ErrPending = errors.New("preview pending, review and confirm the same attempt again to activate it")
	ErrUnknown = errors.New("publication status unknown, check with the platform before retrying")
	address    = regexp.MustCompile(`^https://[a-z0-9][-.a-z0-9]{0,251}[a-z0-9]$`)
	display    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 /._:@+-]{0,199}$`)
)

// Offer describes one immutable platform attempt. ID is a comparison
// value, never a credential. The platform authenticates each request.
type Offer struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Owner     string `json:"owner"`
	Revision  string `json:"revision"`
	Audience  string `json:"audience"`
	Target    string `json:"target"`
	ExpiresAt string `json:"expiresAt"`
}

// Valid requires a complete, displayable, unexpired review.
func (o Offer) Valid(now time.Time) bool {
	deadline, err := time.Parse(time.RFC3339Nano, o.ExpiresAt)
	return err == nil && now.Before(deadline) && address.MatchString(o.URL) &&
		display.MatchString(o.ID) && display.MatchString(o.Revision) && display.MatchString(o.Owner) &&
		display.MatchString(o.Audience) && display.MatchString(o.Target)
}

// Request selects a registered checkout and project. A review never writes a route.
type Request struct {
	File     string `json:"file"`
	Project  string `json:"project"`
	Action   string `json:"action"`
	Reviewed *Offer `json:"reviewed,omitempty"`
}

// Response omits platform diagnostics, including credentials and policy internals.
type Response struct {
	Outcome string `json:"outcome"`
	Offer   Offer  `json:"offer"`
}

// Available checks the protected system socket without making a connection.
func Available() bool {
	dir, err := os.Lstat(filepath.Dir(socket))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0022 != 0 {
		return false
	}
	owner, ok := dir.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != 0 {
		return false
	}
	info, err := os.Lstat(socket)
	return err == nil && info.Mode()&os.ModeSocket != 0 && info.Mode().Perm()&0002 == 0
}

// Review asks the platform for the caller's current approved attempt.
func Review(ctx context.Context, file, project string) (Offer, error) {
	return exchange(ctx, Request{File: file, Project: project, Action: "review"})
}

// Publish submits only the exact attempt previously reviewed.
func Publish(ctx context.Context, file, project string, reviewed Offer) (Offer, error) {
	if !reviewed.Valid(time.Now()) {
		return Offer{}, ErrDenied
	}
	return exchange(ctx, Request{File: file, Project: project, Action: "publish", Reviewed: &reviewed})
}

func exchange(ctx context.Context, r Request) (Offer, error) {
	if !Available() || r.File == "" || r.Project == "" {
		return Offer{}, ErrDenied
	}
	path, err := filepath.Abs(r.File)
	if err != nil {
		return Offer{}, ErrDenied
	}
	r.File, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Offer{}, ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, WorkTimeout+responseGrace)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return Offer{}, ErrDenied
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	return r.send(conn)
}

func (r Request) send(conn io.ReadWriter) (Offer, error) {
	var result Response
	if json.NewEncoder(conn).Encode(r) != nil {
		return Offer{}, ErrDenied
	}
	err := json.NewDecoder(io.LimitReader(conn, MaxMessage)).Decode(&result)
	// A lost reply after submission cannot tell us whether the route is live.
	if r.Reviewed != nil && (err != nil || result.Outcome == "unknown") {
		return Offer{}, ErrUnknown
	}
	if err != nil {
		return Offer{}, ErrDenied
	}
	if result.Outcome == "pending" && r.Reviewed != nil {
		return Offer{}, ErrPending
	}
	if result.Outcome != r.Action || !result.Offer.Valid(time.Now()) ||
		(r.Reviewed != nil && *r.Reviewed != result.Offer) {
		return Offer{}, ErrDenied
	}
	return result.Offer, nil
}
