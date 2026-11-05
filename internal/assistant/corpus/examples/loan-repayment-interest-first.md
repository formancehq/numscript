# Loan repayment: interest first, then principal

**Request:** A borrower makes a loan repayment from their wallet. The payment first covers the interest due (computed by our loan system), and the rest reduces the principal.

The loan account went negative when the loan was disbursed (`@loans:...` with overdraft), so paying into it brings it back toward 0. If the payment is less than the interest due, all of it goes to interest.
