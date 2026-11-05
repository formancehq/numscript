# Record the wallet balance left after a payment

**Request:** When a customer pays a merchant, save in the transaction metadata how much is left in the customer's wallet after the payment, so our receipts can show it.

`balance()` used in a statement (here inside `set_tx_meta`) needs the `experimental-mid-script-function-call` flag. It reads the balance at that point of the script, so it already includes the payment. A `balance()` in `vars` would read the balance before the payment.
