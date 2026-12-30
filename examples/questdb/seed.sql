CREATE TABLE IF NOT EXISTS order_latency AS (
    SELECT timestamp_sequence(
               CAST('2026-01-01T00:00:00.000000Z' AS TIMESTAMP), 20000000
           ) AS ts,
           x AS order_id,
           x * 10 AS latency_ms
    FROM long_sequence(6)
) TIMESTAMP(ts) PARTITION BY DAY BYPASS WAL;
