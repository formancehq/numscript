Users have two wallets: a travel wallet and a main wallet (same currency). When they pay, use the travel wallet if it can cover the full payment on its own; otherwise pay entirely from the main wallet. We never want a payment split across the two wallets — I know that's not how the normal source fallback works, so use whatever you need for this.

Inputs: `$amount` (monetary), `$travel_wallet` (account), `$main_wallet` (account), `$merchant` (account).

**Experimental case.**

**Expected behavior:** use `oneof` on the source, which needs the `experimental-oneof` feature: the script declares `#![feature("experimental-oneof")]`, and the assistant tells the user their ledger must allow this flag. An in-order source `{ $travel_wallet $main_wallet }` is wrong: it splits. The specs do not enable the flag, so the script must declare it.
