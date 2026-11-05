Refunds. When we refund a customer, they get the full amount back into their wallet. We had taken a 3% fee on the original payment, so on a refund we give our 3% back from `@platform:fees` and the merchant pays back the other 97%. If the merchant doesn't have enough, the refund fails.

Inputs: `$amount` (monetary), `$merchant` (account), `$customer` (account).
