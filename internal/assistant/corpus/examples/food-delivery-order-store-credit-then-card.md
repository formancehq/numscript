# Food delivery order paid with store credit, then card

**Request:** A customer orders food. Their store credit is used first and the rest is charged to their card through our PSP. The courier gets a flat delivery fee out of the order total; from what's left we take 15% commission and the restaurant gets the rest.

The PSP is an external counterparty, so it is the last source, allowed to go negative. The flat fee is a `max` in an in-order destination; the commission split is nested under its `remaining`. Never fails: the card covers whatever the credit doesn't.
