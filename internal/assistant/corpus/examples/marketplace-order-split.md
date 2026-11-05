# Marketplace order split between sellers

**Request:** A customer pays one basket containing items from two sellers. Each seller gets the price of their items minus our 10% commission.

One `send` of the total: the in-order destination gives the first `$items_1` to seller 1's split and the rest to seller 2's, each with its own commission, so the commission is computed per seller. For more sellers, add one `max ... to { ... }` line per seller before the last `remaining`.
