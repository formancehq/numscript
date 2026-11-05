Card payments: the merchant pays a 1.5% processing fee, but never more than 5 EUR per transaction. The card money comes in from `@psp:adyen` (external, it can go negative). Fee goes to `@platform:fees`, the rest to the merchant. Amounts are EUR with cents.

Inputs: `$amount` (monetary), `$merchant` (account).
