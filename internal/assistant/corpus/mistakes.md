# Common mistakes

| Wrong | Right | Why |
|---|---|---|
| `[USD/2 10.50]` | `[USD/2 1050]` | Amounts are integers in the smallest unit. |
| `[USD 1050]` when the user means cents | `[USD/2 1050]` | `USD` and `USD/2` are different assets. |
| `{ $fee to @fees  remaining to @seller }` with `monetary $fee` | `{ max $fee to @fees  remaining to @seller }` | Splits take portions; a fixed amount needs `max`. |
| `{ 50% to @a  30% to @b }` | `{ 50% to @a  remaining to @b }` (or make it sum to 100%) | Without `remaining`, portions must sum to 100%. |
| `{ max [USD/2 500] from @a  remaining from @b }` | `{ max [USD/2 500] from @a  @b }` | `remaining from` only exists in split sources. |
| `{ max [USD/2 500] to @a  @b }` | `{ max [USD/2 500] to @a  remaining to @b }` | An in-order destination must end with `remaining`. |
| `destination = @a allowing unbounded overdraft` | overdraft on the source | Overdraft is only for sources. |
| `send [USD/2 *] (source = @world ...)` | a fixed amount, or a bounded source | `@world` has no "all". |
| `source = @world` for a real bank or customer | `@banks:x allowing unbounded overdraft` | `@world` hides who the money came from; reserve it for minting/external entry if the user wants that. |
| `send $amount * 2 (...)`, `$amount / 2` | split destinations, or compute outside | No multiplication/division of monetaries. |
| `vars { number $rate }` used as a percentage | `portion $rate` (`"2.5%"`), or `$rate / 100` | Numbers aren't portions. |
| `@users:$id` without the flag | `account $user` passing `"users:42"`, or enable `experimental-account-interpolation` | Variables in account names are experimental. |
| `send balance(@a, USD/2) (...)` without the flag | `vars { monetary $b = balance(@a, USD/2) }` then `send $b` | Function calls outside `vars` are experimental. |
| Fee charged by a second `send` from the receiver, when receiver may have 0 | one `send` of the gross amount with an in-order destination | The second send can fail on missing funds. |
| Expecting `remaining` to absorb rounding: `{ 1/3 to @a  1/3 to @b  remaining to @c }` of 100 → 33, 33, 34 | it gives 34, 33, 33 | Leftover units go to entries in written order; put the account that should absorb rounding first. |
| `boolean`, `if`, `for`, `date` | ask for values as variables | They don't exist. |
| Two `send`s from the same account, each assuming the starting balance | Account for the first send | Statements see the balances left by previous statements. |
| Variable given as `"@users:1"` or `"10.50 USD"` | `"users:1"`, `"USD/2 1050"` | Variable value formats. |
| `monetary $amount` used next to literals like `max [USD/2 500]` | `number $amount` and `send [USD/2 $amount]` | If the asset is fixed by the script anyway, take only the number; `check` warns otherwise. |
