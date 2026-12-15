// no user ever has a negative balance
inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
inv fees_non_negative: bal(@fees, USD/2) >= 0

// @world only issues money. Not inductive on its own (see weak.spec):
// conservation is what rules out a user holding money @world never issued
inv world_only_issues: bal(@world, USD/2) <= 0
inv conservation: bal(@world, USD/2) + bal(@users:alice, USD/2) + bal(@users:bob, USD/2) + bal(@fees, USD/2) == 0

// the fee account never gives money back
step fees_never_decrease: after(@fees, USD/2) >= before(@fees, USD/2)
// a user is never left with a negative balance by a run
step runs_keep_users_non_negative: forall @u in @users:*: success => after(@u, USD/2) >= 0

// steps scoped to one script may name its variables
// a deposit credits exactly its amount
step deposit_credits on deposit_n: success => delta(@users:alice, USD/2) == $n
// false: a deposit of 0 succeeds
step deposit_positive on deposit_n: success => $n > 0
