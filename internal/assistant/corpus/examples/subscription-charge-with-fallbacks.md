# Subscription charge with fallbacks

**Request:** Charge a monthly subscription. Use the customer's promo credit first, then their wallet, then their credit line, which can go negative up to their credit limit.

An in-order source drains each account before moving to the next. The credit line is the last one, with a bounded overdraft set by `$credit_limit`. Fails only if all three together can't cover the price.
