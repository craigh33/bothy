# Order latency in QuestDB

Run from this directory with Bothy, local Docker Compose, curl and jq. The [Compose project](compose.yaml) gives QuestDB a private volume and a dynamic loopback port. The port serves both the web console and [SQL API](https://questdb.com/docs/connect/compatibility/rest-api/).

```sh
bothy plan
bothy up
address=$(bothy ports --json | jq -er '."questdb:9000"')
api="http://$address/api/v1/sql/execute"
curl -fsSG --retry 15 --retry-all-errors --retry-delay 1 "$api" --data-urlencode query@seed.sql
curl -fsSG "$api" --data-urlencode query@latency.sql | jq '.dataset'
```

[The seed](seed.sql) inserts six synthetic orders, 20 seconds apart, only when creating the table. This single-writer fixture uses [`BYPASS WAL`](https://questdb.com/docs/query/sql/create-table/) so you can query it immediately. [The query](latency.sql) groups them by minute.

| Minute in UTC | Orders | Mean latency |
| --- | ---: | ---: |
| 00:00 | 3 | 20 ms |
| 00:01 | 3 | 50 ms |

## Check retention

Stop and start the workspace. Docker can assign a new port. Query the saved rows before running the seed again.

```sh
bothy down
bothy up
address=$(bothy ports --json | jq -er '."questdb:9000"')
curl -fsSG --retry 15 --retry-all-errors --retry-delay 1 "http://$address/api/v1/sql/execute" --data-urlencode query@latency.sql | jq '.dataset'
bothy down
```

Expect the same two rows. Use `-e fresh` on each Bothy command to start with a separate volume. `bothy down` keeps named volumes. This example uses the SQL response to check readiness.
