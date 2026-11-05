# Payroll with automatic savings

**Request:** On payday, pay each employee's gross salary from the payroll account: the tax withholding goes to the tax account and the net salary to the employee's wallet. Employees who opted in then get a share of their net salary moved from their wallet to their savings pot.

Two statements: the second one moves money the first one just credited, which works because each statement sees the balances left by the previous one. `$net` is computed in `vars`; `remaining kept` leaves the rest of the net salary in the wallet. Pass `$savings_rate` = `"0%"` for employees who didn't opt in.
