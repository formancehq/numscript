# Card capture with a fee

**Request:** The merchant captures an authorization, possibly for less than what was authorized (e.g. 80.00 held, 72.50 captured). Pay the merchant the captured amount minus our 2% fee, and give whatever is left on the hold back to the customer's wallet.

One send-all from the hold account: the first `max $amount` goes through the fee split, the rest returns to the wallet, so the hold always ends at 0. The asset of the send-all is a variable (`$currency` = `"USD/2"`): writing `[USD/2 *]` together with `max $amount` makes `check` warn that `$amount` must be USD/2. If the capture is larger than the hold, the merchant only gets what was held; use a fixed `send $amount` from the hold instead if that should fail.
