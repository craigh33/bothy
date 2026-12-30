# Private previews for platform teams

[All docs](../README.md)

[The Go service](../../internal/preview) is an internal integration point. A trusted platform must supply identity, policy and expiry enforcement. Bothy can request a route from a trusted broker. Only the platform can publish it. Opening an existing team URL is independent of this service.

## Required platform controls

- Reserve a DNS suffix and a TLS listener on an approved Gateway. Restrict route attachment and writes to the platform namespace. Keep project jobs, charts and hooks out of that namespace and the platform state directory.
- Put an authenticating proxy in the same namespace. It must be the only path to a preview. Reject requests with no verified identity, mismatched host or unavailable policy. Strip inbound identity headers, protect upstream connections and terminate streams at expiry.
- Provide a private durable directory owned by the platform account with mode `0700`. All writers, the proxy and the cleanup worker need the same state with file locks and atomic rename. Preserve retired generations across restarts.

## Connect the service

1. Implement `Platform.Resolve` using the authenticated job and trusted CI records. Bind the stable project ID and PR number to a monotonically increasing generation, revision, owner, runner claim, cluster, namespace UID, Service UID and port. Pin the existing project policy and an absolute deadline. A cancellation must resolve the original job.
2. Implement `Platform.Verify` against live platform state. Confirm the latest attempt, matching deployment identities, protected listener, proxy UIDs, policy and independent deadline enforcement. Return an error for any unknown value. Never infer permissions from project files or Kubernetes labels.
3. Configure `Kubernetes` with the HTTPS API server, expected Gateway controller name and the platform's authenticated transport. Limit its access to [HTTPRoutes](https://gateway-api.sigs.k8s.io/reference/api-types/httproute/) in the platform namespace. The adapter checks the route's single listener, hostname, proxy backend and current `Accepted` and `ResolvedRefs` conditions. Updates and [deletes](https://kubernetes.io/docs/reference/kubernetes-api/definitions/preconditions-v1-meta/) require the observed UID and resource version.
4. Call `Service.Publish` from the trusted controller. Retry `ErrPending` with the same job. A replacement keeps the address, for example `https://pr-42-shop.preview.example`, and advances the route version. A lost create response needs a verified publish retry to pin the observed UID before automatic removal.
5. For every proxy request call `Service.Authorize` with the canonical host. Implement `Platform.Membership` using the visitor's verified identity and live project membership. Forward only to the returned target with its pinned identities. Deny on error. Never cache a grant.
6. Call `Service.Cancel` for a stopped job. Schedule `Service.Reconcile` on the platform independently of the runner and retry failed cleanups. Admission stops at the deadline even if the route still exists.

## Connect local clients

For opt-in sharing, the platform installs a broker on the developer's machine. Bothy never installs a daemon or asks for administrator rights. Without this integration, keep using an [existing team link](../reference/projects.md).

- Provide a Unix socket at `/var/run/bothy/preview.sock` in a root-owned directory without group or world write permission. Restrict socket access to intended users. Authenticate the local peer and enforce the team's existing sign-in policy on each request.
- Pass the authenticated context and socket connection to `preview.Broker.Serve`. Its `Select` callback must map the peer, registered checkout and selected managed service to an authorised CI attempt. Treat the file path and service name as lookup keys only. Reject unregistered or linked services, expired sessions, revoked membership and missing publish permission. Supply the inherited audience from policy.
- A review returns the exact URL, target, owner, revision, audience and deadline. Publication checks the reviewed attempt again. The comparison ID grants no access. For a pending route, repeat **Share** and confirm the same attempt once the gateway is ready. Review alone leaves the route pending.
- Honour the request context in platform callbacks. The broker allows 20 seconds for a request, including lock waits. Pass a shorter deadline in the context if needed. The client allows 25 seconds including connection time. A lost publish reply leaves the outcome unknown. Verify the attempt and route before retrying. Keep cancellation and expiry independent of the desktop session.

## Exercise the contract

From the repository root, run the isolated fixtures. They use simulated CI, policy and Gateway API responses. No cluster or credentials are required.

```sh
make generate-mocks
go test -race ./internal/preview/...
go test -race -tags integration ./tests/integration -run '^TestPreviewBroker$'
```

The tests cover handover, cancellation, revocation, lost write responses and expiry after runner exit. Validate authentication, TLS, admission restrictions and cleanup on an isolated platform before enabling sharing.

## Qualify the shop preview

Run [Qualify private previews](../../.github/workflows/preview-gateways.yaml) from GitHub Actions. It also runs on pull requests changing the workflow, preview service, shop example or gateway fixtures. Each job gets a disposable [Kind v0.33.0 cluster](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0) with Kubernetes 1.36.4 and the [Gateway API v1.6.1 standard channel](https://github.com/kubernetes-sigs/gateway-api/releases/tag/v1.6.1).

| Controller under test | Listener |
| --- | --- |
| [Istio 1.32.2](https://istio.io/latest/docs/releases/supported-releases/) | `istio` class, [ClusterIP annotation](https://istio.io/latest/docs/setup/getting-started/) |
| [NGINX Gateway Fabric 2.7.2](https://github.com/nginx/nginx-gateway-fabric/tree/v2.7.2/charts/nginx-gateway-fabric) | `nginx` class, `nginx.service.type=ClusterIP` |

The job summary records each passing version. The same HTTPS URL serves two isolated shop orders. Tests reject stale cancellation, anonymous visitors, outsiders and revoked members. They kill the second caller, check that access expires while the route still exists, then repeat cleanup. The workflow deletes the cluster on exit.

The test uses private DNS inside its client, a temporary certificate, fixture identities and an in-cluster proxy. It does not qualify public DNS, a team's identity provider, other controller versions or the retired community ingress-nginx controller. Where temporary routing is unavailable, use the [existing team URL](../reference/cli.md#view-a-team-preview). Opening that link requires no route writes.
