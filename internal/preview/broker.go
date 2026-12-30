package preview

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"time"

	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
)

// Broker binds an authenticated local peer to a platform-approved checkout,
// managed service, active job and audience. The platform must look up the
// registration independently. Never execute or open a client-supplied path.
type Broker struct {
	Select func(ctx context.Context, file, project string) (*Service, string, error)
}

// Serve handles one request on a platform-authenticated connection. Supply any
// tighter deadline in ctx. The platform verifies the peer and closes the connection.
func (b Broker) Serve(ctx context.Context, conn io.ReadWriter) error {
	ctx, cancel := context.WithTimeout(ctx, previewbroker.WorkTimeout)
	defer cancel()
	if socket, ok := conn.(net.Conn); ok {
		deadline, _ := ctx.Deadline()
		if err := socket.SetDeadline(deadline); err != nil {
			return err
		}
	}
	var req previewbroker.Request
	dec := json.NewDecoder(io.LimitReader(conn, previewbroker.MaxMessage))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return ErrDenied
	}
	result, err := b.handle(ctx, req)
	switch {
	case errors.Is(err, ErrPending):
		result = previewbroker.Response{Outcome: "pending"}
	case req.Action == "publish" && (errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil):
		result = previewbroker.Response{Outcome: "unknown"}
	case err != nil:
		result = previewbroker.Response{Outcome: "denied"}
	}
	return json.NewEncoder(conn).Encode(result)
}

func (b Broker) handle(ctx context.Context, req previewbroker.Request) (previewbroker.Response, error) {
	var empty previewbroker.Response
	if b.Select == nil || !filepath.IsAbs(req.File) || filepath.Clean(req.File) != req.File || req.Project == "" ||
		ctx.Err() != nil {
		return empty, ErrDenied
	}
	service, audience, err := b.Select(ctx, req.File, req.Project)
	if err != nil || service == nil {
		return empty, ErrDenied
	}
	run, err := service.resolve(ctx)
	if err != nil || !service.protected(ctx, run) {
		return empty, ErrDenied
	}
	// Compare the full run, gateway and checkout even if a replacement has
	// identical visible fields. Never accept the identifier as authorisation.
	binding, err := json.Marshal([]any{req.File, req.Project, run, service.Gateway, audience})
	if err != nil {
		return empty, ErrDenied
	}
	offer := previewbroker.Offer{
		ID:    fmt.Sprintf("%x", sha256.Sum256(binding)),
		URL:   "https://" + run.name() + "." + service.Gateway.Domain,
		Owner: run.Owner, Audience: audience, Revision: run.Revision,
		ExpiresAt: run.ExpiresAt.Format(time.RFC3339Nano),
		Target:    fmt.Sprintf("%s/%s/%s:%d", run.ClusterID, run.Namespace, run.Service, run.Port),
	}
	if !offer.Valid(service.now()) {
		return empty, ErrDenied
	}
	switch req.Action {
	case "review":
		if req.Reviewed != nil {
			return empty, ErrDenied
		}
	case "publish":
		if req.Reviewed == nil || *req.Reviewed != offer {
			return empty, ErrDenied
		}
		if _, err = service.publish(ctx, run); err != nil {
			return empty, err
		}
	default:
		return empty, ErrDenied
	}
	return previewbroker.Response{Outcome: req.Action, Offer: offer}, nil
}
