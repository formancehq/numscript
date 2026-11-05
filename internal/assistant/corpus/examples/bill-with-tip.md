# Restaurant bill with a tip

**Request:** A diner pays a restaurant bill by card and adds a tip. The tip goes entirely to the staff tip pool; we take a 3% fee on the bill only, and the restaurant gets the rest.

The card processor is an external counterparty, so it's a named account allowed to go negative. The diner is charged `$bill + $tip` in one `send`: the tip is carved out first with `max $tip`, and the fee split applies to what's left (the bill). A tip of 0 produces no tip posting.
