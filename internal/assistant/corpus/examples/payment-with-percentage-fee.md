# Payment with a percentage fee

**Request:** A customer pays a merchant from their wallet. We keep a 2.5% commission, the merchant gets the rest. Amount, customer and merchant change every time.

The fee is deducted from what the merchant receives (the customer pays exactly `$amount`). The commission rate is fixed in the script; make it a `portion` variable if it varies per merchant. Fails if the wallet has less than `$amount`.
