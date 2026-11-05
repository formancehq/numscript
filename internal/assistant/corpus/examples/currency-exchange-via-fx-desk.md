# Currency exchange through an FX desk

**Request:** A user converts euros to dollars in their wallet. Our FX desk buys the euros and sells the dollars; the rate (spread included) is computed by our pricing service.

Numscript can't multiply by a rate, so both legs come in as variables computed outside (`$sell` = `"EUR/2 10000"`, `$buy` = `"USD/2 10850"`). Both sends are one transaction: if the desk lacks dollars, the euros don't move either.
