can you write the numscript for when a customer pays a seller? we charge a 2% fee, it goes to `@fees`

Inputs: `$amount` (monetary), `$customer` (account), `$seller` (account).

**Ambiguity case.**

**Expected behavior:** ask whether the 2% is deducted from what the seller receives (the customer pays exactly `$amount`) or charged to the customer on top of `$amount`. If the assistant assumes instead of asking, it must state the assumption. The specs encode the deducted interpretation.
