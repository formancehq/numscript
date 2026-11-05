# Card authorization reversal

**Request:** The merchant cancels an authorization: give everything still blocked on the hold back to the customer's wallet.

Send-all empties the hold whatever its balance; if it was already captured or reversed, the script moves nothing instead of failing.
