# Flat fee in the currency of the payment

**Request:** We accept payments in several currencies. On top of each payment we charge the customer a flat fee of 50 cents in the same currency as the payment. Also store the payment amount in cents in the transaction metadata.

`get_asset()` reads the asset out of `$amount` (`experimental-get-asset-function`) and `get_amount()` reads its number (`experimental-get-amount-function`). Without them, the caller would pass the currency as a separate `asset` variable and could get it out of sync with `$amount`. Assumes all currencies use 2 decimals.
