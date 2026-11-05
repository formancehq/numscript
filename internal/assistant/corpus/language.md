# Numscript language reference

Numscript describes one ledger transaction. Running a script produces a list of **postings** (`source → destination, asset, amount`), plus optional transaction and account metadata. The whole script succeeds or fails as one unit: if any statement fails, no posting is committed.

## Program layout

```numscript
// optional: feature flags (see experimental.md)
#![feature("experimental-oneof")]

// optional: variables, provided by the caller or computed
vars {
  monetary $amount
  account $user
}

// statements: send, save, function calls (set_tx_meta, set_account_meta)
send $amount (
  source = $user
  destination = @platform:revenue
)
set_tx_meta("type", "subscription")
```

Comments: `// line` and `/* block */`.

## Values

| Kind | Syntax | Notes |
|---|---|---|
| Asset | `USD/2`, `EUR/2`, `BTC/8`, `JPY`, `COIN` | Uppercase letters/digits. `/N` = number of decimals. `USD/2` and `USD` are **different assets**. |
| Monetary | `[USD/2 1250]` | Amount is an integer in the **smallest unit**: `[USD/2 1250]` = 12.50 USD. Never write decimals in an amount. |
| Send-all | `[USD/2 *]` | Only as the amount of `send` or `save`: "everything available". |
| Account | `@users:1234:wallet` | Segments of `[a-zA-Z0-9_-]` separated by `:`. |
| Number | `100`, `1_000_000` | Integer. |
| Portion | `15%`, `12.5%`, `1/3`, `$a / $b` | A fraction between 0 and 1. |
| String | `"text"` | |

`@world` is a special account: it can always pay any amount (infinite overdraft). Use it to bring money **into** the ledger (deposits, minting, top-ups from outside). It cannot be used with send-all (`[USD/2 *]` from `@world` fails).

## Variables

```numscript
vars {
  monetary $amount                       // "USD/2 1000"
  monetary $tip                          // "USD/2 150"
  account  $merchant                     // "merchants:42"  (no @)
  account  $order                        // "orders:981"
  asset    $currency                     // "USD/2"
  number   $quantity                     // "3"
  portion  $fee_rate                     // "2.5%" or "1/40"
  string   $order_id                     // "ord_123"
  account  $seller = meta($order, "seller")       // read account metadata
  monetary $bal    = balance(@users:1, USD/2)     // read a balance
  monetary $total  = $amount + $tip               // arithmetic
}
```

- Variables without `=` must be supplied by the caller, always as strings (format shown in comments above).
- `meta(account, "key")` reads metadata of an account and parses it as the declared type. Fails if the key is missing.
- `balance(account, asset)` returns the current balance as a monetary (0 for an account never used). Fails if the balance is negative.
- Arithmetic: `+` and `-` on monetaries of the same asset, or on numbers. `$a / $b` on numbers gives a **portion** (`$n / 100` with `$n = 15` is `15%`), never a number. Monetaries cannot be multiplied or divided.
- A monetary can also be built from parts: `[$currency $quantity]`, `[USD/2 $cents]`. When the script fixes the asset anyway (literal caps like `max [USD/2 500]`), take a `number` and write `[USD/2 $cents]`: `check` warns about a `monetary` variable that can only ever have one asset.
- Calling functions like `balance()` or `meta()` **outside** `vars {}` (e.g. `send balance(@a, USD/2) (...)`) needs the `experimental-mid-script-function-call` flag. Inside `vars {}` they need no flag.
- Variables inside account names (`@users:$id:wallet`) need the `experimental-account-interpolation` flag. Without it, pass the whole account as an `account` variable (`$wallet` = `"users:42:wallet"`).

## send

```numscript
send <amount> (
  source = <source>
  destination = <destination>
)
```

`<amount>` is a monetary literal, a monetary variable, an expression (`$price + $fee`), or send-all `[USD/2 *]`.

- Sending 0 is allowed and produces no posting. Sending a negative amount fails.
- With a fixed amount, the sources must provide **exactly** that amount, otherwise the whole transaction fails with "Not enough funds" (missing funds).
- With send-all, the amount is whatever the sources can give (0 if nothing; no error).
- Statements run top to bottom, and each one sees the balances left by the previous ones. Two `send [USD/2 60]` from an account holding 100 fail on the second one.

## Sources (where money comes from)

| Form | Example | Meaning |
|---|---|---|
| Account | `@users:1` / `$user` | Takes from that account; it cannot go below 0. |
| Unbounded overdraft | `@bank allowing unbounded overdraft` | The account may go negative without limit. Typical for external counterparties (banks, card networks, PSPs). |
| Bounded overdraft | `@users:1 allowing overdraft up to [USD/2 5000]` | May go down to −50.00. |
| Capped | `max [USD/2 2000] from @promo` | Takes at most 20.00 from this source (less if it has less). |
| In order | `{ @gift_card @wallet @card allowing unbounded overdraft }` | Drains the first, then the next, etc., until the amount is reached. |
| Split | `{ 50% from @a remaining from @b }` | Each source pays a fixed share. If one source can't pay its share, the transaction fails (no fallback to the others). |

Forms nest freely: `{ max [USD/2 500] from @promo  @wallet }`, `max [USD/2 70] from @a allowing overdraft up to [USD/2 50]`.

Notes:
- Overdraft clauses only exist on sources, never on destinations.
- A balance of an asset the account doesn't hold counts as 0 (`USD/2` and `EUR/2` are separate balances).
- An in-order block uses a bare account as its last fallback; `remaining from` is only for splits.
- Send-all with a bounded overdraft takes the balance plus the overdraft room: balance 100, `allowing overdraft up to [USD/2 50]` → sends 150; balance −50, up to 200 → sends 150.
- Portions in splits can be literals (`15%`, `1/3`), `portion` variables (`$rate to @fees`) or expressions (`$n / 100 kept`).

## Destinations (where money goes)

| Form | Example | Meaning |
|---|---|---|
| Account | `@merchants:1` / `$merchant` | Receives everything. |
| Split by portion | `{ 10% to @fees  remaining to @seller }` | Shares of the amount. |
| In order with caps | `{ max [USD/2 500] to @fees  remaining to @seller }` | Fills each capped destination in order; `remaining` gets the rest. |
| Kept | `remaining kept` / `10% kept` / `max [USD/2 5] kept` | That part is **not moved**: it stays in the source. |

Moving a percentage of an amount (e.g. 1.5% cashback of `$purchase`) without moving the amount itself: `send $purchase ( source = @platform:cashback allowing unbounded overdraft  destination = { 1.5% to $wallet  remaining kept } )`.

Destinations nest: `{ 20% to { 50% to @a remaining to @b } remaining to @c }`.

Split rules:
- Without `remaining`, portions must sum to exactly 100%; otherwise the script fails ("portions sum should be 1").
- With `remaining`, the listed portions must sum to at most 100%; `remaining` gets the rest.
- Rounding: each share is rounded down; leftover units are then given one at a time to the entries **in the order they're written** — `remaining` is just one of the entries, it does **not** absorb the rounding. 100 split `1/3, 1/3, remaining` → 34, 33, 33 (the first entry gets the extra unit). 1000 × 12.5% → 125. To make a specific account absorb rounding, list it first.
- A monetary is not a portion: to take a **fixed** fee, use an in-order block: `{ max $fee to @fees  remaining to @seller }`.
- An in-order destination block always ends with `remaining to ...` or `remaining kept`. Caps fill in order: 50 sent to `{ max 30 to @a  max 30 to @b  remaining to @c }` → a 30, b 20, c 0.

## How sources are matched to destinations

Funds flow like a queue: the money taken from the sources (in order) is handed to the destinations (in order). Zero-sized shares produce no posting, and postings for the same source→destination pair are not merged (one per destination clause). With sources `{ @a @b }` (a has 50) and destinations `{ max [USD/2 5] to @c  remaining to @b }` for 100, the postings are `a→c 5`, `a→b 45`, `b→b 50`. Postings from an account to itself are allowed.

## save

```numscript
save [USD/2 1000] from @users:1   // 10.00 of this account can't be used by the rest of the script
save $amount from $user
save [USD/2 *] from @users:1     // the whole balance is protected
```

`save` only affects the rest of this script (nothing is stored). Saving more than the balance is not an error: it protects everything there is. Typical use: "send everything except a reserve": `save [USD/2 1000] from @a` then `send [USD/2 *] (source = @a ...)`.

## Metadata

```numscript
set_tx_meta("order_id", $order_id)           // transaction metadata
set_tx_meta("amount", $amount)               // any value: string, number, monetary, account, portion, asset
set_account_meta(@users:1, "tier", "gold")    // account metadata
```

A script with only metadata calls is valid and produces no postings.

## Errors at a glance

| Error | Cause |
|---|---|
| Not enough funds (missing funds) | Sources can't provide the exact amount. |
| Cannot send negative amount | Amount < 0 (often from `$a - $b`). |
| portions sum should be 1 | Split without `remaining` not summing to 100%, or portions over 100%. |
| cannot take all balance from an unbounded source | `[X *]` from `@world` or from an unbounded overdraft. |
| Cannot fetch negative balance | `balance()` on an account below 0. |
| doesn't have metadata associated to the key | `meta()` key missing. |
| Variable is missing | Caller didn't provide a variable without default. |
| this feature is experimental | Construct needs a feature flag (see experimental.md). |
