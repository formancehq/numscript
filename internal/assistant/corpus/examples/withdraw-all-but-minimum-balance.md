# Withdraw everything except a minimum balance

**Request:** Users can withdraw their whole EUR wallet to their bank account, but 10.00 EUR must always stay in the wallet.

`save` protects the minimum for the rest of the script, then send-all takes whatever is left. If the wallet has 10.00 or less, nothing is withdrawn and the script still succeeds.
