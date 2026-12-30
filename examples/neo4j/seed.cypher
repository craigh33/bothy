UNWIND [
  {order: 1, items: ['Tea', 'Oats']},
  {order: 2, items: ['Tea', 'Oats']},
  {order: 3, items: ['Tea', 'Jam']},
  {order: 4, items: ['Jam', 'Bread']}
] AS basket
MERGE (o:Order {id: basket.order})
WITH o, basket
UNWIND basket.items AS item
MERGE (p:Product {name: item})
MERGE (o)-[:CONTAINS]->(p);
