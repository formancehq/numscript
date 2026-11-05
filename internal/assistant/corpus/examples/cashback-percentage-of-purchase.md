# Cashback as a percentage of a purchase

**Request:** After a card purchase, credit the customer's wallet with 1.5% cashback. The cashback is a marketing expense.

Numscript can't multiply a monetary by a percentage, but a split can: send the purchase amount and keep everything except the cashback share (`remaining kept`), so only the 1.5% actually moves. The expense account is allowed to go negative, which tracks the total cashback spent. Rounding: 1.5% of 19.99 is 0.29985; both shares are rounded down (0.29 and 19.69) and the leftover cent goes to the first entry, so the customer gets 0.30.
