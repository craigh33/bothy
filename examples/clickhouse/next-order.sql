INSERT INTO orders
SELECT 4, 'Perth', 250
WHERE 4 NOT IN (SELECT order_id FROM orders);
