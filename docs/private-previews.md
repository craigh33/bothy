# Private previews for platform teams

[The Go service](../internal/preview) is an internal integration point. Bothy ships without a platform adapter. The CLI cannot create routes or grant access. Opening an existing team URL is independent of this service.

## Required platform controls

- Reserve a DNS suffix and a TLS listener on an approved Gateway. Restrict route attachment and writes to the platform namespace. Keep project jobs, charts and hooks out of that namespace and the platform state directory.
- Put an authenticating proxy in the same namespace. It must be the only path to a preview. Reject requests with no verified identity, mismatched host or unavailable policy. Strip inbound identity headers, protect upstream connections and terminate streams at expiry.
- Provide a private durable directory owned by the platform account with mode `0700`. All writers, the proxy and the cleanup worker need the same state with file locks and atomic rename. Preserve retired generations across restarts.

## Connect the service

1. Implement `Platform.Resolve` using the authenticated job and trusted CI records. Bind the stable project ID and PR number to a monotonically increasing generation, revision, owner, runner claim, cluster, namespace UID, Service UID and port. Pin the existing project policy and an absolute deadline. A cancellation must resolve the original job.
2. Implement `Platform.Verify` against live platform state. Confirm the latest attempt, matching deployment identities, protected listener, proxy UIDs, policy and independent deadline enforcement. Return an error for any unknown value. Never infer permissions from project files or Kubernetes labels.
3. Implement `Routes` using [Gateway API v1 HTTPRoute](https://gateway-api.sigs.k8s.io/reference/api-types/httproute/). Compare the live route with `Route.Manifest()`, including the single proxy backend and exact listener. Reject extra filters, references or changes to ownership. Wait for [current status](https://gateway-api.sigs.k8s.io/docs/concepts/troubleshooting/) on the approved parent and controller. Use create-only writes for new routes and conditional updates and [deletes](https://kubernetes.io/docs/reference/kubernetes-api/definitions/delete-options-v1-meta/) with both UID and resource version.
4. Call `Service.Publish` from the trusted controller. Retry `ErrPending` with the same job. A replacement keeps the address, for example `https://pr-42-shop.preview.example`, and advances the route version. A lost create response needs a verified publish retry to pin the observed UID before automatic removal.
5. For every proxy request call `Service.Authorize` with the canonical host. Implement `Platform.Membership` using the visitor's verified identity and live project membership. Forward only to the returned target with its pinned identities. Deny on error. Never cache a grant.
6. Call `Service.Cancel` for a stopped job. Schedule `Service.Reconcile` on the platform independently of the runner and retry failed cleanups. Admission stops at the deadline even if the route still exists.

## Exercise the contract

From the repository root, run the isolated fixtures. They use simulated CI, policy and Gateway API responses. No cluster or credentials are required.

```sh
make generate-mocks
go test -race ./internal/preview
```

The tests cover handover, cancellation, revocation, lost write responses and expiry after runner exit. Validate authentication, TLS, admission restrictions and cleanup on an isolated platform before enabling sharing.
