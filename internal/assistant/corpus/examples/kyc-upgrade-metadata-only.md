# KYC upgrade (metadata only)

**Request:** When a user passes identity verification, record their new KYC level and their new daily spending limit on their wallet account, and keep the review id on the transaction. No money moves.

A script with only metadata calls is valid and produces a transaction with no postings. The limit is stored as a monetary so other scripts can read it back with `meta()`.
