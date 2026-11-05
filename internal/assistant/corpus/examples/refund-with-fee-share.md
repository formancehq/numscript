# Refund with the platform's fee share

**Request:** Refund a customer (fully or partially) for a payment where we had taken a 2.5% commission. The merchant gives back their share and we give back our commission on the refunded amount.

A split source: 2.5% from the fees account, the rest from the merchant, so the customer gets exactly `$amount`. A split has no fallback: if the merchant can't pay its share, the refund fails (add `allowing unbounded overdraft` on `$merchant` to let it go negative instead).
