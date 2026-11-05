When a customer wires money to us we credit their account in the ledger. The money comes from our bank account, which is `@banks:bnp:main` in the ledger; that account mirrors the real bank so it goes negative as deposits come in. Please also store the wire reference on the transaction under the key `wire_reference`.

Inputs: `$amount` (monetary), `$customer` (account), `$reference` (string).
