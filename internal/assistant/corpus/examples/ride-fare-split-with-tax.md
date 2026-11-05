# Ride fare split with commission and VAT

**Request:** A rider pays a ride fare from their wallet. The platform keeps a 20% commission, which includes 20% VAT; the driver gets the other 80%.

Nested splits: the commission is split again into VAT (1/6 of a VAT-inclusive amount at 20%) and net revenue. Every share, `remaining` included, is rounded down, and leftover cents go to the entries in the order they are written: on a 10.01 fare the commission gets 2.01 (VAT 0.34, revenue 1.67) and the driver 8.00.
