# Pay from a single wallet, never split

**Request:** Customers have a gift card balance and a main wallet. Pay with the gift card if it covers the whole price, otherwise with the main wallet. Never split one payment across both.

`oneof` takes everything from the first source that can pay the whole amount by itself; this needs the `experimental-oneof` flag. A normal `{ ... }` source would drain the gift card and take the rest from the wallet. Fails if neither can pay the whole amount.
