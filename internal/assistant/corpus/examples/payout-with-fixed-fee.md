# Payout to bank with a fixed fee

**Request:** A user withdraws money from their wallet to their bank account. We charge a flat payout fee on top: the user receives the full amount they asked for, and the fee is taken from the wallet as well.

The wallet pays `$amount + $fee` in one `send`; the in-order destination gives exactly `$fee` to fees (a fixed amount needs `max`, not a portion) and the rest to the bank. Fails if the wallet can't cover both.
