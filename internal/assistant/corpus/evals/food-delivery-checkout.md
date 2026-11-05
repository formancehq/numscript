Food delivery checkout. The customer pays everything from their wallet:
- the food price goes to the restaurant
- the delivery fee goes to `@platform:delivery`
- the tip goes entirely to the courier (it can be zero)

Tag the transaction with the order id under the key `order_id`. It's all or nothing: if the wallet can't pay the whole thing, nothing should be paid.

Inputs: `$food` (monetary), `$delivery_fee` (monetary), `$tip` (monetary), `$customer` (account), `$restaurant` (account), `$courier` (account), `$order_id` (string).
