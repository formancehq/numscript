need a script that moves the user's money to their savings account

Inputs: `$user` (account), `$savings` (account).

**Ambiguity case.**

**Expected behavior:** ask whether to move the whole balance or a specific amount (in which case the script needs an extra `$amount` input), and which currency/asset (there's no amount or asset in the inputs). If the assistant assumes instead of asking, it must state the assumptions. The specs encode: move the whole `USD/2` balance, doing nothing when it's empty.
