# Capture reserved funds and release the rest

**Request:** When a customer orders, we set aside the estimated price in a reserved part of their wallet. When the order ships, charge the final price from the reservation and give the unused part back to the wallet.

`scoped($user, "reserved")` is a separate sub-balance of the same account (`experimental-scoped-function` flag; using it in a statement also needs `experimental-mid-script-function-call`). The second send empties the reservation back into the wallet. Fails if the final price is above the reserved amount.
