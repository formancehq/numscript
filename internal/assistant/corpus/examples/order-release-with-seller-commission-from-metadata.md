# Release an order with the seller's commission from metadata

**Request:** When an order is delivered, release its funds from the order account. The order account has the seller in its metadata, and each seller has their negotiated commission rate in their own metadata. We get the commission, the seller gets the rest.

`meta()` in `vars` reads the seller from the order, then the rate from the seller, parsed as `account` and `portion`. The script fails if either key is missing.
