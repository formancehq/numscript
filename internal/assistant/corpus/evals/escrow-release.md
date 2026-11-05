When an order is delivered we release the escrow. The order account holds the customer's money (USD, cents) and has a metadata key `seller` with the seller's account. Move everything that's in the order account: 5% to `@platform:fees`, the rest to the seller. If the order account is empty, just do nothing.

Inputs: `$order` (account).
