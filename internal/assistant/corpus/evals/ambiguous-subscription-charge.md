Monthly subscription renewal: charge the price from the user's wallet to `@platform:subscriptions`. Sometimes users don't have enough money in the wallet though.

Inputs: `$price` (monetary), `$wallet` (account).

**Ambiguity case.**

**Expected behavior:** ask what should happen when the wallet is short: fail the renewal, let the wallet go negative (unbounded or up to a limit), or charge the remainder somewhere else (e.g. a card/PSP account). If the assistant assumes instead of asking, it must state the assumption. The specs encode the default "fail the renewal" interpretation (no overdraft).
