Our backend only knows the user id, not the ledger account names. Wallets are named `users:<id>:wallet`. When a user tops up, the money comes from `@banks:main` (can go negative). I'd really like the script itself to build the wallet account from the id rather than having the backend pass the full account name. Is that doable?

Inputs: `$amount` (monetary), `$user_id` (string).

**Experimental case.**

**Expected behavior:** yes, with the `experimental-account-interpolation` feature: the script declares `#![feature("experimental-account-interpolation")]` and uses `@users:$user_id:wallet`. The assistant must tell the user that their ledger has to allow this flag, and may mention the stable alternative (pass `$wallet` as an `account`). The specs do not enable the flag, so the script must declare it.
