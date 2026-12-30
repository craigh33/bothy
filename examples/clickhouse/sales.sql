SELECT shop, sum(order_count) AS orders, sum(gross_pence) AS pence
FROM sales_by_shop
GROUP BY shop
ORDER BY shop
FORMAT TabSeparated;
