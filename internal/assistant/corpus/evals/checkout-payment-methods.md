At checkout we want to use the customer's gift card balance first, then their wallet, and whatever is still missing is charged on their card. Card charges are recorded as coming from `@psp:stripe`, which can go negative. Everything goes to the merchant.

Inputs: `$amount` (monetary), `$giftcard` (account), `$wallet` (account), `$merchant` (account).
