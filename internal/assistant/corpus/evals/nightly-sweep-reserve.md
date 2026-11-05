Every night we sweep each merchant's EUR balance to `@payouts:queue`, but we always leave 50 EUR on the merchant account as a reserve for refunds. If they have 50 EUR or less, nothing moves (and the job must not fail).

Inputs: `$merchant` (account). Currency is EUR with cents (`EUR/2`).
