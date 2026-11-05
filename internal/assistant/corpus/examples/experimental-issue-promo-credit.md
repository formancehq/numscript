# Issue promotional credit

**Request:** Give a user a 10 USD welcome bonus. It must stay separate from the money they deposited, so we can tell how much of their balance is promotional.

The bonus is tagged with the color `PROMO` (`experimental-asset-colors` flag). It lands in a separate balance of the same account and asset, and only a source that names `PROMO` can spend it. The marketing budget account goes negative by the total bonus issued.
