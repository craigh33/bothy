MATCH (:Product {name: 'Tea'})<-[:CONTAINS]-(o:Order)-[:CONTAINS]->(p:Product)
WHERE p.name <> 'Tea'
RETURN p.name AS product, count(DISTINCT o) AS orders
ORDER BY orders DESC, product;
