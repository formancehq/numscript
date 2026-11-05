# Escrow release minus commission

**Request:** The buyer's payment for an order sits in an escrow account until delivery. When the order is delivered, release it to the seller and keep our 10% commission.

Funding the escrow is a plain `send $amount (source = $buyer destination = $escrow)` with one escrow account per order (`$escrow` = `"escrow:orders:981"`). The release sends everything in it, so partial or repeated releases can't leave money behind; an empty escrow moves nothing.
