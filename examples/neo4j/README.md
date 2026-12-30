# Products bought together in Neo4j

Find which products appear in the same orders as tea. This example runs Neo4j Community in a private Compose network with no published ports.

## Start the graph

Run these commands in this directory with Bothy, Docker Compose and jq installed. Enter a new password of at least 12 characters at the hidden prompt. Save it in your password manager for this workspace. [Neo4j keeps the initial password](https://neo4j.com/docs/operations-manual/current/docker/introduction/) in the data volume across restarts.

```sh
read -rs NEO4J_PASSWORD
export NEO4J_PASSWORD
project=$(bothy plan --json | jq -er '.compose.project')
bothy up
bothy wait --timeout 120s
```

## Query the orders

Run [Cypher Shell](https://neo4j.com/docs/operations-manual/current/cypher-shell/) inside the container. The [seed](seed.cypher) creates four orders. The [query](recommend.cypher) follows each order containing tea to its other products.

```sh
docker compose -p "$project" exec -T -e NEO4J_PASSWORD graph cypher-shell -u neo4j --format plain < seed.cypher
docker compose -p "$project" exec -T -e NEO4J_PASSWORD graph cypher-shell -u neo4j --format plain < recommend.cypher
```

Oats appears twice and jam once. Bread appears only in an order without tea.

```sh
docker compose -p "$project" exec -T -e NEO4J_PASSWORD graph cypher-shell -u neo4j --format plain < next-order.cypher
docker compose -p "$project" exec -T -e NEO4J_PASSWORD graph cypher-shell -u neo4j --format plain < recommend.cypher
bothy down
unset NEO4J_PASSWORD
```

The [fifth order](next-order.cypher) brings jam level with oats at two orders each. Rerunning the files reuses the same nodes and relationships. To verify retention, start again with the same password and run the query before loading any orders.
