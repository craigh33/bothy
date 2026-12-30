CREATE TABLE IF NOT EXISTS orders (
    order_id UInt32,
    shop String,
    pence UInt32
) ENGINE = MergeTree ORDER BY order_id;

CREATE TABLE IF NOT EXISTS sales_by_shop (
    shop String,
    order_count UInt64,
    gross_pence UInt64
) ENGINE = SummingMergeTree ORDER BY shop;

CREATE MATERIALIZED VIEW IF NOT EXISTS rollup TO sales_by_shop AS
SELECT shop, count() AS order_count, sum(pence) AS gross_pence
FROM orders
GROUP BY shop;

INSERT INTO orders
SELECT * FROM VALUES(
    'order_id UInt32, shop String, pence UInt32',
    (1, 'Dundee', 1200),
    (2, 'Perth', 800),
    (3, 'Dundee', 650)
)
WHERE order_id NOT IN (SELECT order_id FROM orders);
