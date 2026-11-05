# Card authorization hold

**Request:** When a card payment is authorized, block the amount on the customer's wallet so they can't spend it, without paying the merchant yet. One hold account per authorization.

The hold is a move to a dedicated account (`$hold` = `"holds:auth_123"`); the money stays in the ledger and is later captured (see card-authorization-capture) or released (see card-authorization-reversal). Fails if the wallet is short, which declines the authorization.
