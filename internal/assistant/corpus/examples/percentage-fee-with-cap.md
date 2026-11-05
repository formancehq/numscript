# Percentage fee with a maximum

**Request:** Merchants pay a 2% fee on each payment, but never more than 1.00 per payment. The customer pays the amount from their wallet.

The 2% share goes through an inner in-order block: at most `$fee_cap` to fees, anything above the cap back to the merchant. Below 50.00 the fee is a plain 2%.
