# Close an account and record its final balance

**Request:** When a customer closes their account, move their whole USD balance to the payouts queue, mark the account as closed, and store the amount we paid out on the account.

`balance()` in `vars` reads the balance before the transfer, so the same value is sent and stored. Fails if the balance is negative (it can't be closed while in debt).
