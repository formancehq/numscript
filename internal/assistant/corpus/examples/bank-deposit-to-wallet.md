# Bank deposit into a wallet

**Request:** When a customer's bank transfer arrives on our bank account, credit their wallet with the amount and keep the bank reference on the transaction.

The bank is an external counterparty, so its ledger account may go negative without limit (`@banks:main` mirrors what the bank owes us); this is better than `@world` because the ledger shows which bank the money came from.
