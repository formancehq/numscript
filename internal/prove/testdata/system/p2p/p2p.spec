// no user ever has a negative balance, whoever the user is
inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
inv treasury_non_negative: bal(@treasury, USD/2) >= 0

// a transfer between users creates no money
step transfer_leaves_world on transfer: delta(@world, USD/2) == 0
// a deposit credits the user it names, when the id is one segment
step deposit_credits on deposit: forall @u in @users:*: success => delta(@u, USD/2) >= 0
// only @world pays for a deposit
step deposit_is_paid_by_world on deposit: success => sent(@world, USD/2) == $n
// false: a payout from @world takes from @world
step payout_leaves_world on payout: delta(@world, USD/2) == 0
step payout_leaves_world_otherwise on payout: $from != @world and $to != @world => delta(@world, USD/2) == 0
// false: a payout can drain the treasury
step payout_spares_treasury on payout: delta(@treasury, USD/2) >= 0
