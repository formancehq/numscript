# Repay a credit line before crediting the wallet

**Request:** Users can spend on credit, which makes their `credit` account negative. When their salary arrives, first bring the credit account back to zero, then put the rest in their wallet.

`overdraft()` returns how far below zero an account is (0 if it isn't negative); this needs the `experimental-overdraft-function` flag. The deposit comes from the bank, which can go negative.
