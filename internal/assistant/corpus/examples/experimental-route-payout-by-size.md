# Route a payout by its size

**Request:** Merchant payouts up to 1,000 EUR go out through instant payouts. Bigger payouts go through a regular bank transfer. A payout is never split between the two.

A `oneof` destination gives the whole amount to the first `max` that can hold it, otherwise to `remaining`; this needs the `experimental-oneof` flag. A normal `{ ... }` destination would send 1,000 EUR instantly and the rest by bank transfer.
