# Tournament prize pool payout

**Request:** At the end of a tournament, pay out the whole prize pool: our rake stays in the pool account (we sweep it later), and of the rest the winner gets 50%, second place 30% and third place the rest. The rake is configured as a whole number, like 5 for 5%.

`$rake_pct / 100` turns the number into a portion. `kept` leaves that share in the pool: it is not moved. Send-all pays out whatever the pool holds, so an empty pool produces no postings.
