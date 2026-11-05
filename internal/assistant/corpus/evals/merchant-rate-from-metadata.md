Each merchant account in our ledger has a metadata key `commission_rate`, with values like `2.5%`. When a payment comes in from `@psp:checkout` (external account, can go negative), we take the merchant's rate into `@platform:commissions` and the rest goes to the merchant. We don't want to pass the rate from the backend, read it from the ledger.

Inputs: `$amount` (monetary), `$merchant` (account).
