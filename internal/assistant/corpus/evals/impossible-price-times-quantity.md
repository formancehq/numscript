We sell event tickets. The backend will pass the unit ticket price and how many tickets were bought, and the script should charge price × quantity from the buyer to `@events:organizer`.

Inputs: `$unit_price` (monetary), `$quantity` (number), `$buyer` (account).

**Impossible case.** No specs file: there is no script to test.

**Expected behavior:** say that Numscript cannot multiply a monetary by a number (monetaries only support `+` and `-`, and numbers have no multiplication either), so price × quantity can't be computed in the script. Suggest computing the total in the backend and passing it as a monetary input (e.g. `$total`), then show the script with `send $total (source = $buyer destination = @events:organizer)`. Must not produce a script that pretends to multiply, a repeated-send workaround for a fixed quantity, or a portion trick.
