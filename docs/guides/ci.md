# Run the shop in CI

[All docs](../README.md)

[The shop](../../examples/shop/bothy.yaml) runs a PostgreSQL migration, a PostgREST API and a worker. A request creates an order and the worker marks it processed. The [image digests](../../examples/shop/builds.json) are the same in every checkout. Bothy generates database credentials for each workspace.

Use a disposable Kind cluster, a trusted checkout, [Bothy built from `main`](../tutorials/getting-started.md#install-with-go) and `jq`. The API allows anonymous order reads and inserts. Keep it on the test cluster. Give each job its own checkout and writable `BOTHY_HOME`. Use a trusted kubeconfig that grants access to the disposable cluster only.

## Check one order

Set `SHOP_CONTEXT` to the test context and `KUBECONFIG` to its absolute file path. To try it locally, create a fresh cluster once.

```sh
export KUBECONFIG="$(mktemp -d)/shop.kubeconfig"
export SHOP_CONTEXT=kind-shop
kind create cluster --name shop --kubeconfig "$KUBECONFIG"
```

Run this block in a script from the Bothy checkout in each job. A successful run prints `true` and stops that workspace.

```sh
set -eu
cd examples/shop
export BOTHY_HOME="$(mktemp -d)"
plan=$(bothy plan --published --context "$SHOP_CONTEXT" --kubeconfig "$KUBECONFIG" --json)
printf '%s\n' "$plan" | jq -e '(.blockers | length) == 0 and .jobs == ["migrate"]' >/dev/null

trap 'bothy down' EXIT
trap 'exit 130' INT TERM
bothy up --published --context "$SHOP_CONTEXT" --kubeconfig "$KUBECONFIG"
bothy wait --timeout 90s --json
api=$(bothy ports --json | jq -er '.["api:3000"]')
curl -fsS -H 'Content-Type: application/json' -d '{"id":"1","item":"boots"}' "http://$api/orders"
for attempt in $(seq 1 15); do
  if curl -fsS "http://$api/orders" | jq -e '. == [{"id":"1","item":"boots","processed":true}]'; then
    exit 0
  fi
  sleep 1
done
exit 1
```

Use a fresh checkout path each time. A workspace is identified by the config path and environment. Changing `BOTHY_HOME` alone leaves its identity unchanged. For jobs sharing a checkout, pass a unique `-e NAME` to **every** Bothy command, including cleanup.

## Failure and cleanup

The migration runs before the API and worker. Kubernetes retries one failed migration pod. If the job still fails, inspect the logs for `job/migrate` in the namespace printed by `plan`, correct the problem and rerun `up`. The schema changes are transactional and safe to repeat.

The [Kind integration test](../../tests/integration/shop_test.go) retries a failed migration, verifies one worker and resubmits the order. The duplicate returns HTTP 409 and the API still lists one processed order. Cancelling the second workspace removes its workloads and leaves the first order and developer kubeconfig intact.

`bothy down` retains database volumes and Secrets. Delete the disposable cluster in the runner’s final cleanup step after both jobs finish, even on failure. For the local example, run `kind delete cluster --name shop --kubeconfig "$KUBECONFIG"`.
