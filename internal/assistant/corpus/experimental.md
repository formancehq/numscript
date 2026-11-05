# Experimental features

These constructs only work when the matching feature flag is enabled. Enable flags at the top of the script:

```numscript
#![feature("experimental-account-interpolation", "experimental-oneof")]
```

Rules for using them:
- Prefer the stable language. Use an experimental feature only when the user asks for it, or when the request can't be expressed without it.
- When you use one, put the `#![feature(...)]` line in the script and tell the user which flag their ledger must allow.
- A missing or misspelled flag fails **when the script runs** with `this feature is experimental. You need the '<flag>' feature flag to enable it`. `check` does not detect it, so always run scripts that use these features.

## Variables inside account names — `experimental-account-interpolation`

```numscript
#![feature("experimental-account-interpolation")]
vars {
  string $user_id
}
send [USD/2 1000] (
  source = @world
  destination = @users:$user_id:wallet
)
```

Variables of type `string`, `number` or `account` can be used as segments. Without this flag, pass the full account as an `account` variable instead.

## Function calls outside `vars` — `experimental-mid-script-function-call`

Allows `balance()`, `meta()` and other functions directly in statements. Each call sees the balances **as they are at that point** of the script.

```numscript
#![feature("experimental-mid-script-function-call")]
send [USD/2 3000] (
  source = @users:1
  destination = @merchants:1
)
// sends whatever is left after the first send
send balance(@users:1, USD/2) (
  source = @users:1
  destination = @savings:1
)
```

## First source/destination that fits — `experimental-oneof`

Source: uses the **first** entry that can pay the whole amount by itself (no mixing). Fails if none can.

```numscript
#![feature("experimental-oneof")]
send [USD/2 5000] (
  source = oneof {
    @users:1:eur_wallet
    @users:1:main
    @users:1:credit allowing overdraft up to [USD/2 10000]
  }
  destination = @merchants:1
)
```

Destination: same shape as an in-order destination block (`max ... to`, ending in `remaining`); the **first** entry whose cap can take the whole amount gets all of it; otherwise `remaining` gets all of it.

```numscript
#![feature("experimental-oneof")]
vars {
  number $amount
}
send [USD/2 $amount] (
  source = @world
  destination = oneof {
    max [USD/2 10000] to @small_payments
    remaining to @large_payments
  }
)
```

## Debt of an account — `experimental-overdraft-function`

`overdraft(account, asset)` returns how far below zero the account is, as a positive monetary (0 if the balance isn't negative).

```numscript
#![feature("experimental-overdraft-function")]
vars {
  monetary $debt = overdraft(@users:1, USD/2)
}
// repay the debt first, keep the rest of the payment in the user's wallet
send [USD/2 5000] (
  source = @bank allowing unbounded overdraft
  destination = {
    max $debt to @users:1
    remaining to @users:1:savings
  }
)
```

## Split a monetary — `experimental-get-asset-function`, `experimental-get-amount-function`

```numscript
#![feature("experimental-get-asset-function", "experimental-get-amount-function")]
vars {
  monetary $price
  asset  $currency = get_asset($price)
  number $cents    = get_amount($price)
}
set_tx_meta("currency", $currency)
set_tx_meta("cents", $cents)
```

## Colored funds — `experimental-asset-colors`

A color is a tag on money of the same asset (e.g. promotional money vs. real money). Colored funds are a separate balance and can only be spent by a source that names the color.

```numscript
#![feature("experimental-asset-colors")]
// issue promotional credit tagged PROMO
send [USD/2 1000] (
  source = @world \ "PROMO"
  destination = @users:1
)
```

- Syntax: `<account> \ "COLOR"` on a **source** only (also with overdraft/max/in-order). Colors are uppercase. A string variable works: `@users:1 \ $color`.
- Money sent from a colored source arrives colored at the destination.
- A source without color only uses the uncolored balance.
- In postings and balances the color is a separate field (`"color": "PROMO"`).

## Pay in another unit of the same currency — `experimental-asset-scaling`

`<account> with scaling through <swap account>` lets the source also use its balances of the same currency at other scales (`EUR`, `EUR/3`, ...), converting them via the swap account. Conversions happen in whole units of the other scale, so more than needed may be converted; the extra stays in the source at the new scale. The swap account needs no balance (it may go negative). If the balances can't cover the amount, missing funds.

```numscript
#![feature("experimental-asset-scaling")]
send [EUR/2 400] (
  source = @users:1 with scaling through @swap
  destination = @merchants:1
)
```

With `@users:1` holding `EUR 4`, this produces `users:1 → swap EUR 4`, `swap → users:1 EUR/2 400`, `users:1 → merchants:1 EUR/2 400`.

## Sub-balances — `experimental-scoped-function`

`scoped(account, "scope")` designates a separate, named sub-balance of an account. It can be used anywhere an account is used as source or destination, and in `balance()`. Using it in a statement also needs `experimental-mid-script-function-call`.

```numscript
#![feature("experimental-scoped-function", "experimental-mid-script-function-call")]
send [USD/2 1000] (
  source = scoped(@users:1, "reserved")
  destination = @merchants:1
)
```

A scoped account cannot be stored in metadata or turned into a string.
