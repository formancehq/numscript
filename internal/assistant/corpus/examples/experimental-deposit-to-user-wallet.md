# Deposit to a wallet built from the user id

**Request:** A user tops up their wallet by card through Stripe. Our backend only has the user id and the amount; the wallet account is always `users:<id>:wallet`.

`$user_id` is a `string` used as a segment of the account name: this needs the `experimental-account-interpolation` flag. Without it, pass the full account as an `account` variable. `@psp:stripe` goes negative by what Stripe owes us.
