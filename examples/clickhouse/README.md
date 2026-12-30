# Order totals in ClickHouse

Run a small sales pipeline in Docker Compose. Each new order updates a per-shop summary through an [incremental materialized view](https://clickhouse.com/docs/materialized-view/incremental-materialized-view). All amounts are in pence.

From this folder, with Bothy, Docker Compose and jq installed, start the [warehouse](compose.yaml). Bothy assigns the project name and waits for a SQL health check. The [ClickHouse client](https://clickhouse.com/docs/get-started/setup/self-managed/docker) runs inside the container. No host port is published.

```sh
project=$(bothy plan --json | jq -er '.compose.project')
bothy up
bothy wait --timeout 90s
docker compose -p "$project" exec -T warehouse clickhouse-client --multiquery < seed.sql
docker compose -p "$project" exec -T warehouse clickhouse-client < sales.sql
```

The [seed](seed.sql) creates the tables and inserts three synthetic orders. The [report](sales.sql) reads the summary table. Expect two Dundee orders totalling 1850 and one Perth order for 800.

## Add an order

```sh
docker compose -p "$project" exec -T warehouse clickhouse-client < next-order.sql
docker compose -p "$project" exec -T warehouse clickhouse-client < sales.sql
bothy down
```

Perth now has two orders totalling 1050. Dundee stays at 1850. The [fourth order](next-order.sql) and the seed skip IDs already present when run one at a time.

The named volume survives `bothy down`. Start the workspace again and run the report without seeding to check retention. For a fresh dataset, add `-e fresh` to every Bothy command, including `plan`, and use the new project name.
