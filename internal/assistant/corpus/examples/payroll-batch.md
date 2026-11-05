# Payroll for several employees

**Request:** Pay this month's salaries to three employees from the company account, in one transaction: either everyone is paid or nobody is.

One `send` per employee; the script is atomic, so if the company account runs out on the last salary, no salary is paid. Each `send` sees what the previous ones left.
