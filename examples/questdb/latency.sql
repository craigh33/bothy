SELECT ts, count() AS orders, avg(latency_ms) AS mean_ms
FROM order_latency
SAMPLE BY 1m ALIGN TO CALENDAR;
