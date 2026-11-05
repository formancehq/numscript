Users can withdraw money to their bank. We charge a flat fee **on top** of the withdrawal: e.g. they withdraw 100€ and 1.50€ more is taken from their wallet. The withdrawn amount goes to `@payouts:pending` and the fee to `@platform:fees`. If the wallet can't cover both, nothing should happen at all.

Inputs: `$amount` (monetary), `$fee` (monetary), `$wallet` (account).
