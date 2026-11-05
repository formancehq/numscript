# Loan installment: fees, then interest, then principal

**Request:** When a borrower pays a loan installment, the payment first covers any late fees due, then the interest due, and only what's left reduces the principal. The amounts due are computed by our loan system.

An in-order destination fills each `max` in turn and `remaining` gets the rest. A partial payment that doesn't cover the fees and interest pays nothing toward the principal. Fails if the borrower's wallet is short.
