# Pay from balances held at different precisions

**Request:** Our users hold USDC from two sources: card top-ups booked in cents (`USDC/2`) and on-chain deposits booked with 6 decimals (`USDC/6`). A purchase is priced in cents and should be paid from both, as if they were one balance.

`with scaling through @swap` lets the source convert its other `USDC` balances to `USDC/2` through `@swap` (`experimental-asset-scaling` flag). It uses the `USDC/2` balance first, then converts only what's missing. Conversions must be whole cents: fails with missing funds if they can't cover the price.
