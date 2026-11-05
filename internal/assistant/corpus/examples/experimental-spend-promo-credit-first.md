# Spend promotional credit before real money

**Request:** Users can have promotional credit (tagged PROMO) and normal money in the same wallet. When they buy something, use up the promo credit first and pay the rest with their normal balance.

An in-order source lists the `PROMO` colored balance first, then the account without color, which only uses the uncolored balance (`experimental-asset-colors` flag). Each part arrives at the merchant with its own color: the merchant ends up with a `PROMO` balance and a normal one. Fails if both together are short.
