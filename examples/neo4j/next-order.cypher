MERGE (o:Order {id: 5})
WITH o
UNWIND ['Tea', 'Jam'] AS item
MERGE (p:Product {name: item})
MERGE (o)-[:CONTAINS]->(p);
